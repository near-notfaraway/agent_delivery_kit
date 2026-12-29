package delivery_control

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// UpdateDeliveryCorrection derives a narrow patch from the caller's verified snapshot.
func UpdateDeliveryCorrection(path, id, commit, pushEvidence, expectedSHA256 string) error {
	path, err := canonicalDeliveryPath(path)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != expectedSHA256 {
		return fmt.Errorf("delivery %s changed; reread before recording correction", path)
	}
	var record deliveryRecord
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &record) != nil || json.Unmarshal(data, &fields) != nil || fields == nil {
		return fmt.Errorf("delivery must contain a JSON object")
	}
	correctionIndex := -1
	for i, repair := range record.Corrections {
		if repair.ID == id {
			if correctionIndex != -1 {
				return fmt.Errorf("ambiguous correction %q", id)
			}
			correctionIndex = i
		}
	}
	if correctionIndex == -1 {
		return fmt.Errorf("correction %q is not registered", id)
	}
	repair := record.Corrections[correctionIndex]
	if repair.CancelledAt != "" || repair.SupersededBy != "" || inactiveRecord(repair.Status) ||
		repair.ApprovalID == "" || !hasEvidence(repair.Review) || !hasEvidence(repair.Validation) ||
		!slices.ContainsFunc(record.Approvals, func(a approvalRecord) bool {
			return a.ID == repair.ApprovalID && a.CorrectionID == id && a.usable()
		}) {
		return fmt.Errorf("correction %q needs active scoped approval, review and validation", id)
	}
	repositoryIndex := -1
	repoKey := repair.Repo
	if repoKey == "" {
		repoKey = repair.TaskID
	}
	for i, repo := range record.Repositories {
		worktree := repo.Worktree
		if worktree == "" {
			worktree = repo.WorktreePath
		}
		if repoKey != "" && (repoKey == repo.Alias || repoKey == repo.Repo || sameWorktree(repoKey, worktree)) {
			if repositoryIndex != -1 {
				return fmt.Errorf("ambiguous repository for correction %q", id)
			}
			repositoryIndex = i
		}
	}
	if repositoryIndex == -1 {
		return fmt.Errorf("correction %q has no registered repository", id)
	}
	repo := record.Repositories[repositoryIndex]
	worktree := repo.Worktree
	if worktree == "" {
		worktree = repo.WorktreePath
	}
	repair.Commit = commit
	if !localCommit(worktree, commit) ||
		(!containsCommit(worktree, repair.OriginalCommit, commit) && !repair.equivalentRebase(worktree, repair.OriginalCommit, commit)) ||
		(repo.DeliveryCommit != "" && !containsCommit(worktree, repo.DeliveryCommit, commit) &&
			!repair.equivalentRebase(worktree, repo.DeliveryCommit, commit)) ||
		(repair.ParentCommit != "" && !containsCommit(worktree, repair.ParentCommit, commit)) {
		return fmt.Errorf("correction commit must include the recorded original, parent and current delivery revision")
	}
	var corrections, repositories []map[string]json.RawMessage
	if err := json.Unmarshal(fields["corrections"], &corrections); err != nil {
		return err
	}
	if err := json.Unmarshal(fields["repositories"], &repositories); err != nil {
		return err
	}
	corrections[correctionIndex]["commit"], _ = json.Marshal(commit)
	repositories[repositoryIndex]["delivery_commit"], _ = json.Marshal(commit)
	repositories[repositoryIndex]["delivery_review"] = repair.Review
	repositories[repositoryIndex]["delivery_validation"] = repair.Validation
	patch := map[string]any{"corrections": corrections, "repositories": repositories,
		"updated_at": time.Now().Format(time.RFC3339)}
	if pushEvidence != "" {
		location := pushEvidence
		if !filepath.IsAbs(location) {
			location = filepath.Join(filepath.Dir(path), location)
		}
		location, err = filepath.EvalSymlinks(location)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(filepath.Dir(path), location)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return fmt.Errorf("push evidence must be inside the delivery directory")
		}
		data, err := os.ReadFile(location)
		if err != nil {
			return err
		}
		var push map[string]json.RawMessage
		if json.Unmarshal(data, &push) != nil || push == nil {
			return fmt.Errorf("push evidence must be a JSON object")
		}
		value := func(key string) string {
			var text string
			json.Unmarshal(push[key], &text)
			return text
		}
		repoID := repo.Alias
		if repoID == "" {
			repoID = repo.Repo
		}
		var branch string
		json.Unmarshal(fields["branch"], &branch)
		_, timestampErr := time.Parse(time.RFC3339, value("verified_at"))
		if repoID == "" || value("repo") != repoID || value("commit") != commit || value("remote_commit") != commit ||
			value("remote") == "" || !strings.HasPrefix(value("ref"), "refs/heads/") ||
			(branch != "" && value("ref") != "refs/heads/"+branch) || timestampErr != nil ||
			!slices.Contains([]string{"pushed", "already_synced"}, value("result")) ||
			!slices.Contains([]string{"dependency_handoff", "deployment_validation", "delivery"}, value("purpose")) {
			return fmt.Errorf("push evidence must identify a successful verified push of this repository and commit")
		}
		var pushes []map[string]json.RawMessage
		if raw := fields["pushes"]; len(raw) != 0 {
			if err := json.Unmarshal(raw, &pushes); err != nil {
				return err
			}
		}
		index := slices.IndexFunc(pushes, func(item map[string]json.RawMessage) bool {
			for _, key := range []string{"repo", "remote", "ref", "commit"} {
				var text string
				if json.Unmarshal(item[key], &text) != nil || text != value(key) {
					return false
				}
			}
			return true
		})
		if index == -1 {
			identity := strings.Join([]string{repoID, value("remote"), value("ref"), commit}, ":")
			key, _ := json.Marshal(identity)
			pushes = append(pushes, map[string]json.RawMessage{"id": key})
			index = len(pushes) - 1
		}
		var previousResult, previousCommit string
		json.Unmarshal(pushes[index]["result"], &previousResult)
		json.Unmarshal(pushes[index]["remote_commit"], &previousCommit)
		preserve := slices.Contains([]string{"pushed", "already_synced"}, previousResult) && previousCommit == commit
		for _, key := range []string{"repo", "remote", "ref", "commit", "remote_commit", "purpose", "result", "verified_at"} {
			if preserve && hasEvidence(pushes[index][key]) {
				continue
			}
			pushes[index][key] = push[key]
		}
		if !preserve || !hasEvidence(pushes[index]["evidence"]) {
			pushes[index]["evidence"], _ = json.Marshal(filepath.ToSlash(relative))
		}
		patch["pushes"] = pushes
	}
	encoded, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	return UpdateDelivery(path, encoded, expectedSHA256)
}

// UpdateDelivery applies an object merge patch only to the expected record version.
func UpdateDelivery(path string, patch []byte, expectedSHA256 string) error {
	return UpdateDeliveryWithActivity(path, patch, expectedSHA256, nil)
}

// UpdateDeliveryWithActivity appends an optional fact in the same record transaction.
func UpdateDeliveryWithActivity(path string, patch []byte, expectedSHA256 string, activity []byte) error {
	return updateDelivery(path, patch, expectedSHA256, activity, writeAtomic)
}

func updateDelivery(path string, patch []byte, expectedSHA256 string, activity []byte, publish func(string, []byte) error) error {
	if expectedSHA256 != "absent" {
		digest, err := hex.DecodeString(expectedSHA256)
		if err != nil || len(digest) != sha256.Size {
			return fmt.Errorf("expected version must be a lowercase SHA-256 digest or absent")
		}
		if expectedSHA256 != hex.EncodeToString(digest) {
			return fmt.Errorf("expected SHA-256 digest must be lowercase")
		}
	}
	var changes map[string]json.RawMessage
	if err := json.Unmarshal(patch, &changes); err != nil || changes == nil {
		return fmt.Errorf("delivery patch must be a JSON object")
	}
	path, err := canonicalDeliveryPath(path)
	if err != nil {
		return err
	}
	return withLock(path, func() error {
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && expectedSHA256 == "absent" {
			return fmt.Errorf("delivery %s already exists; reread before updating", path)
		}
		if errors.Is(err, os.ErrNotExist) && expectedSHA256 != "absent" {
			return fmt.Errorf("delivery %s changed or is missing; reread before updating", path)
		}
		if err == nil && fmt.Sprintf("%x", sha256.Sum256(data)) != expectedSHA256 {
			return fmt.Errorf("delivery %s changed; reread and merge before updating", path)
		}
		old := make(map[string]json.RawMessage)
		if err == nil {
			if err := json.Unmarshal(data, &old); err != nil || old == nil {
				return fmt.Errorf("delivery %s must contain a JSON object", path)
			}
		}
		creating := expectedSHA256 == "absent"
		modern := creating || string(old["dashboard_format"]) == "2"
		if _, exists := changes["dashboard_format"]; exists {
			return fmt.Errorf("dashboard_format is managed at creation")
		}
		if !modern && activity != nil {
			return fmt.Errorf("stage activities require dashboard_format 2")
		}
		record := maps.Clone(old)
		if creating {
			record = map[string]json.RawMessage{
				"schema_version":   json.RawMessage(`1`),
				"dashboard_format": json.RawMessage(`2`),
				"status":           json.RawMessage(`"init"`),
				"documents": json.RawMessage(`{
					"requirement":{"path":"requirement.md","review_status":"not_started"},
					"design":{"path":"design.md","review_status":"not_started"}
				}`),
			}
		}
		if err := mergeDeliveryFields(record, changes); err != nil {
			return err
		}
		proposed, err := json.Marshal(record)
		if err != nil {
			return err
		}
		var previous, next deliveryRecord
		if len(data) != 0 {
			if err := json.Unmarshal(data, &previous); err != nil {
				return fmt.Errorf("invalid existing delivery record: %w", err)
			}
		}
		if err := json.Unmarshal(proposed, &next); err != nil {
			return fmt.Errorf("invalid delivery record: %w", err)
		}
		designCandidateChanged := false
		if modern {
			prior := object(object(object(old["documents"])["design"])["review_candidate"])
			pending := object(object(object(record["documents"])["design"])["review_candidate"])
			designCandidateChanged = jsonString(prior["content_sha256"]) != jsonString(pending["content_sha256"])
		}
		if err := applyDeliveryStage(path, previous, next, creating, designCandidateChanged, changes, record, proposed); err != nil {
			return err
		}
		now := time.Now().UTC()
		if modern && !creating {
			if updated, err := time.Parse(time.RFC3339Nano, jsonString(old["updated_at"])); err == nil && !now.After(updated) {
				now = updated.Add(time.Nanosecond)
			}
		}
		if err := writeStageHistory(previous, next, old, record, creating, modern, now); err != nil {
			return err
		}
		var snapshots []pendingSnapshot
		if modern {
			var err error
			snapshots, err = applyDashboardFacts(path, previous, next, old, record, changes, creating, now, activity)
			if err != nil {
				return err
			}
			if !creating && sameDeliveryFacts(old, record) {
				return nil
			}
			setJSON(record, "updated_at", now)
		}
		data, err = json.MarshalIndent(record, "", "  ")
		if err != nil {
			return err
		}
		for _, snapshot := range snapshots {
			if err := snapshot.publish(filepath.Dir(path)); err != nil {
				return err
			}
		}
		return publish(path, append(data, '\n'))
	})
}

// canonicalDeliveryPath makes directory and file aliases use the same target and lock.
func canonicalDeliveryPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}

// mergeDeliveryFields follows JSON Merge Patch semantics without decoding numbers as floats.
func mergeDeliveryFields(record, changes map[string]json.RawMessage) error {
	for key, value := range changes {
		value = bytes.TrimSpace(value)
		if bytes.Equal(value, []byte("null")) {
			delete(record, key)
			continue
		}
		if value[0] != '{' {
			record[key] = value
			continue
		}
		var nested map[string]json.RawMessage
		if err := json.Unmarshal(record[key], &nested); err != nil || nested == nil {
			nested = make(map[string]json.RawMessage)
		}
		var patch map[string]json.RawMessage
		if err := json.Unmarshal(value, &patch); err != nil {
			return err
		}
		if err := mergeDeliveryFields(nested, patch); err != nil {
			return err
		}
		data, err := json.Marshal(nested)
		if err != nil {
			return err
		}
		record[key] = data
	}
	return nil
}
