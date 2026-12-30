package delivery_control

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// repositoryRecord identifies the worktree and its recorded delivery revision.
type repositoryRecord struct {
	Alias          string `json:"alias"`           // Current repository identifier.
	Worktree       string `json:"worktree"`        // Worktree registered for delivery.
	DeliveryCommit string `json:"delivery_commit"` // Explicit current revision.
	Branch         string `json:"branch"`          // Expected checked-out delivery branch.
	BaseCommit     string `json:"base_commit"`     // Pinned preparation baseline.
	Role           string `json:"role"`            // Repository scope, if explicitly recorded.
}

func (r repositoryRecord) carriesDeliveryChanges() bool {
	return r.Role != "read_only_reference" && r.Role != "external"
}

func (r deliveryRecord) checkCompletionCommit(task Task, commit string) error {
	var repo *repositoryRecord
	for i := range r.Repositories {
		candidate := &r.Repositories[i]
		if !sameWorktree(task.Repo, candidate.Worktree) {
			continue
		}
		if repo != nil {
			return fmt.Errorf("task %q: unverified_completion_commit: ambiguous registered worktree", task.ID)
		}
		repo = candidate
	}
	if repo == nil || !repo.carriesDeliveryChanges() || repo.Branch == "" || !fullObjectID(repo.BaseCommit) {
		return fmt.Errorf("task %q: unverified_completion_commit: register the writable worktree, branch and full base_commit", task.ID)
	}
	if !repo.onDeliveryBranch(commit) || !containsCommit(task.Repo, repo.BaseCommit, commit) {
		return fmt.Errorf("task %q: unverified_completion_commit: commit must include baseline %q and be reachable from branch %q", task.ID, repo.BaseCommit, repo.Branch)
	}
	return nil
}

func (r repositoryRecord) onDeliveryBranch(commit string) bool {
	if !r.carriesDeliveryChanges() || r.Branch == "" || !localCommit(r.Worktree, commit) {
		return false
	}
	tip, ok := localGit(r.Worktree, "show-ref", "--verify", "--hash", "refs/heads/"+r.Branch)
	return ok && containsCommit(r.Worktree, commit, strings.TrimSpace(tip))
}

// Recheck changed bindings, not archival annotations on an unchanged revision.
func (r deliveryRecord) checkChangedPointers(previous deliveryRecord) error {
	for _, repo := range r.Repositories {
		if !repo.carriesDeliveryChanges() || repo.DeliveryCommit == "" || slices.Contains(previous.Repositories, repo) {
			continue
		}
		if !repo.onDeliveryBranch(repo.DeliveryCommit) {
			return fmt.Errorf("unverified_delivery_commit: verify repository %q revision on its registered branch %q", repo.Alias, repo.Branch)
		}
	}
	return nil
}

// correctionRecord identifies a repair and the evidence needed to consume it.
type correctionRecord struct {
	ID              string          `json:"id"`                        // Stable correction reference.
	TaskID          string          `json:"task_id"`                   // Task whose result was repaired.
	TaskIDs         []string        `json:"task_ids"`                  // Legacy or multi-task scope.
	Repo            string          `json:"repo"`                      // Repository alias or worktree.
	OriginalCommit  string          `json:"original_task_commit"`      // Original revision, if referenced directly.
	OriginalBase    string          `json:"original_baseline_commit"`  // Baseline before an approved rebase.
	ParentCommit    string          `json:"parent_commit"`             // Replacement baseline for the rebase.
	DeltaEquivalent bool            `json:"approved_delta_equivalent"` // Recorded equivalence requiring Git verification.
	Commit          string          `json:"commit"`                    // Repair commit, if it has been made.
	Review          json.RawMessage `json:"review"`                    // Review evidence reference.
	Validation      json.RawMessage `json:"validation"`                // Validation evidence reference.
	ApprovalID      string          `json:"approval_id"`               // Scoped approval reference.
	Status          string          `json:"status"`                    // Current recorded repair status.
	CancelledAt     string          `json:"cancelled_at"`              // Cancellation time, if present.
	SupersededBy    string          `json:"superseded_by"`             // Replacement repair, if present.
}

// revisionStatus separates historical evidence, recorded pointers and usable inputs.
type revisionStatus struct {
	TaskID         string   `json:"task_id"`                   // Completed task.
	OriginalCommit string   `json:"original_commit,omitempty"` // Immutable result from complete.
	DeliveryCommit string   `json:"delivery_commit,omitempty"` // Current recorded repository pointer.
	ConsumeCommit  string   `json:"consume_commit,omitempty"`  // Revision supported by the available records and local Git.
	Source         string   `json:"source,omitempty"`          // Record supplying the consume revision.
	Corrections    []string `json:"corrections,omitempty"`     // In-scope correction references.
	NextAction     string   `json:"next_action,omitempty"`     // Stable reconciliation hint.
	Detail         string   `json:"detail,omitempty"`          // Reason the hint is present.
}

// readRevision verifies a current revision without replacing historical evidence.
func readRevision(task Task, tasks []Task, record deliveryRecord) revisionStatus {
	view := revisionStatus{TaskID: task.ID}
	if task.Result != nil {
		view.OriginalCommit = task.Result.Commit
	}
	var repo repositoryRecord
	matched := false
	for _, candidate := range record.Repositories {
		if !sameWorktree(task.Repo, candidate.Worktree) {
			continue
		}
		if matched {
			return view.problem("ambiguous_repository", "multiple repository records match this worktree")
		}
		repo, matched = candidate, true
	}
	view.DeliveryCommit = repo.DeliveryCommit
	var repairs []correctionRecord
	for _, repair := range record.Corrections {
		if repair.appliesTo(task, repo, view.OriginalCommit) {
			repairs = append(repairs, repair)
			view.Corrections = append(view.Corrections, repair.ID)
		}
	}
	if len(repairs) > 0 && view.DeliveryCommit == "" {
		return view.problem("reconcile_correction", "verify the repair and record the current delivery commit; do not fall back to the original result")
	}
	if view.OriginalCommit == "" {
		return view.problem("missing_task_result", "recover the original completion evidence")
	}
	commit, source := view.DeliveryCommit, "delivery_commit"
	if commit == "" {
		for _, other := range tasks {
			if other.ID != task.ID && other.Status == "completed" && sameWorktree(task.Repo, other.Repo) &&
				(other.Result == nil || other.Result.Commit != view.OriginalCommit) {
				return view.problem("ambiguous_task_results", "record a current delivery commit that includes all completed work on this worktree")
			}
		}
		commit, source = view.OriginalCommit, "task_result"
	}
	if (source == "delivery_commit" || repo.Branch != "") && !repo.onDeliveryBranch(commit) {
		return view.problem("unverified_delivery_commit", "verify the revision on the registered delivery branch")
	}
	if source == "task_result" && repo.Branch == "" && !localCommit(task.Repo, commit) {
		return view.problem("unverified_delivery_commit", "verify the full revision in the recorded local Git worktree")
	}
	if view.OriginalCommit != commit && !containsCommit(task.Repo, view.OriginalCommit, commit) &&
		!slices.ContainsFunc(repairs, func(repair correctionRecord) bool {
			return repair.equivalentRebase(task.Repo, view.OriginalCommit, commit)
		}) {
		return view.problem("unverified_delivery_commit", "verify that the recorded delivery commit includes the original task result")
	}
	for _, repair := range repairs {
		approved := repair.ApprovalID != "" && repair.ID != "" && slices.ContainsFunc(record.Approvals, func(a approvalRecord) bool {
			return a.ID == repair.ApprovalID && a.CorrectionID == repair.ID && a.usable()
		})
		if !approved || !hasEvidence(repair.Review) || !hasEvidence(repair.Validation) || !containsCommit(task.Repo, repair.Commit, commit) {
			return view.problem("reconcile_correction", fmt.Sprintf("verify correction %q, its scoped approval, review and validation, then reconcile the delivery commit", repair.ID))
		}
	}
	view.ConsumeCommit, view.Source = commit, source
	if source == "task_result" {
		return view.problem("record_delivery_commit", "verify the historical result and fill the missing delivery pointer if needed; do not repeat complete")
	}
	return view
}

func (r correctionRecord) appliesTo(task Task, repo repositoryRecord, original string) bool {
	if r.CancelledAt != "" || r.SupersededBy != "" || inactiveRecord(r.Status) {
		return false
	}
	matchesRepo := r.Repo != "" && (r.Repo == repo.Alias || sameWorktree(r.Repo, task.Repo))
	return r.TaskID == task.ID || slices.Contains(r.TaskIDs, task.ID) ||
		(r.OriginalCommit != "" && r.OriginalCommit == original && (r.Repo == "" || matchesRepo)) ||
		(matchesRepo && r.TaskID == "" && len(r.TaskIDs) == 0 &&
			(r.Commit != "" || r.Status != "" || hasEvidence(r.Review) || hasEvidence(r.Validation)))
}

// equivalentRebase verifies the complete patch across the two recorded baselines.
func (r correctionRecord) equivalentRebase(worktree, original, commit string) bool {
	if !r.DeltaEquivalent || r.OriginalCommit != original ||
		!localCommit(worktree, r.OriginalBase) || !localCommit(worktree, r.ParentCommit) ||
		!containsCommit(worktree, r.OriginalBase, original) ||
		!containsCommit(worktree, r.ParentCommit, r.Commit) ||
		!containsCommit(worktree, r.Commit, commit) {
		return false
	}
	diff := func(base, head string) (string, bool) {
		return localGit(worktree, "-c", "diff.noprefix=false", "diff", "--binary", "--full-index",
			"--no-ext-diff", "--no-textconv", "--no-renames", "--no-color", "--no-relative",
			"--src-prefix=a/", "--dst-prefix=b/", base, head, "--")
	}
	before, beforeOK := diff(r.OriginalBase, original)
	after, afterOK := diff(r.ParentCommit, r.Commit)
	return beforeOK && afterOK && before == after
}

func (r revisionStatus) problem(code, detail string) revisionStatus {
	r.NextAction, r.Detail = code, detail
	return r
}

func inactiveRecord(status string) bool {
	return slices.Contains([]string{"cancelled", "canceled", "cancelled_by_user", "superseded", "revoked", "rejected"}, status)
}

func hasEvidence(raw json.RawMessage) bool {
	switch trimmed := bytes.TrimSpace(raw); {
	case len(trimmed) == 0:
		return false
	case trimmed[0] == '"':
		var text string
		return json.Unmarshal(trimmed, &text) == nil && strings.TrimSpace(text) != ""
	case trimmed[0] == '[':
		var values []json.RawMessage
		return json.Unmarshal(trimmed, &values) == nil && slices.ContainsFunc(values, hasEvidence)
	case trimmed[0] == '{':
		var fields map[string]json.RawMessage
		return json.Unmarshal(trimmed, &fields) == nil && len(fields) > 0
	default:
		return false
	}
}

func sameWorktree(left, right string) bool {
	if !filepath.IsAbs(left) || !filepath.IsAbs(right) {
		return false
	}
	if left == right {
		return true
	}
	a, aErr := os.Stat(left)
	b, bErr := os.Stat(right)
	return aErr == nil && bErr == nil && os.SameFile(a, b)
}

func fullObjectID(commit string) bool {
	if len(commit) != 40 && len(commit) != 64 {
		return false
	}
	_, err := hex.DecodeString(commit)
	return err == nil
}

func localCommit(worktree, commit string) bool {
	if !fullObjectID(commit) {
		return false
	}
	root, ok := localGit(worktree, "rev-parse", "--show-toplevel")
	if !ok || !sameWorktree(worktree, strings.TrimSpace(root)) {
		return false
	}
	kind, ok := localGit(worktree, "cat-file", "-t", commit)
	return ok && strings.TrimSpace(kind) == "commit"
}

func containsCommit(worktree, ancestor, commit string) bool {
	if !fullObjectID(ancestor) {
		return false
	}
	if ancestor == commit {
		return true
	}
	_, ok := localGit(worktree, "merge-base", "--is-ancestor", ancestor, commit)
	return ok
}

// localGit reads objects only from the recorded worktree and disables on-demand fetching.
func localGit(worktree string, args ...string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", worktree}, args...)...)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(key, "GIT_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_NO_REPLACE_OBJECTS=1")
	out, err := cmd.Output()
	return string(out), err == nil
}

// readDecisionLog loads decisions without creating lock files or modifying the log.
func (s *Store) readDecisionLog() ([]Decision, error) {
	path := filepath.Join(filepath.Dir(s.path), "decisions.jsonl")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseDecisionLog(path, data)
}

func parseDecisionLog(path string, data []byte) ([]Decision, error) {
	var decisions []Decision
	byID := map[string]Decision{}
	for i, line := range bytes.Split(data, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var entry Decision
		if err := json.Unmarshal(line, &entry); err != nil {
			return nil, fmt.Errorf("read %s line %d: %w", path, i+1, err)
		}
		if previous, exists := byID[entry.ID]; exists {
			if previous != entry {
				return nil, fmt.Errorf("read %s line %d: conflicting decision %q", path, i+1, entry.ID)
			}
			continue
		}
		byID[entry.ID] = entry
		decisions = append(decisions, entry)
	}
	return decisions, nil
}
