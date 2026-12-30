package delivery_control

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"example.com/agent_delivery_kit/coordctl/internal/delivery_stage"
)

// applyDeliveryStage adapts the locked delivery update to lifecycle facts and evidence checks.
func applyDeliveryStage(path string, previous, next deliveryRecord, creating, designCandidateChanged bool, changes, old, fields map[string]json.RawMessage, proposed []byte) error {
	doc, oldDoc := next.Documents["design"], previous.Documents["design"]
	_, checksChanged := changes["design_checks"]
	_, completionRecorded := changes["completion"]
	_, resumeEdited := changes["resume_status"]
	designChanged := checksChanged || designCandidateChanged || doc != oldDoc
	archive := completionRecorded && !creating && previous.Status != "" && previous.Status != "completed" &&
		next.Status == "completed" && next.ResumeStatus == "" && !designChanged && userConfirmedCloseout(path, proposed)
	update := delivery_stage.Update{
		From: previous.Status, To: next.Status, PreviousResume: previous.ResumeStatus, Resume: next.ResumeStatus,
		ResumeEdited: resumeEdited, Creating: creating, Archive: archive,
		DesignChanged:         designChanged,
		DesignReviewProtected: slices.Contains([]string{"awaiting_review", "awaiting_confirmation", "confirmed"}, doc.ReviewStatus),
		NewDesignConfirmation: doc.Version != "" && doc.ConfirmedVersion == doc.Version &&
			(doc.ConfirmedVersion != oldDoc.ConfirmedVersion || doc.Version != oldDoc.Version),
		ControlChanged: previous.Control.Job != next.Control.Job,
	}
	if update.ControlChanged {
		// A document rollback can temporarily leave the execution stages without retiring the job.
		update.GraphActivated = delivery_stage.ExpectsTaskGraph(previous.Status, previous.ResumeStatus) ||
			slices.ContainsFunc(array(old["history"]), func(event json.RawMessage) bool {
				return delivery_stage.AllowsTaskWrites(jsonString(object(event)["to"]))
			})
	}
	effect, err := delivery_stage.Apply(update, func(check delivery_stage.Check) error {
		return checkStageEvidence(check, path, previous, next, old, fields)
	})
	if err != nil {
		return err
	}
	switch effect {
	case delivery_stage.SaveSource:
		fields["resume_status"], _ = json.Marshal(previous.Status)
	case delivery_stage.ClearResume:
		delete(fields, "resume_status")
	}
	return nil
}

// checkStageEvidence handles the machine's read-only requests for delivery facts.
func checkStageEvidence(check delivery_stage.Check, path string, previous, next deliveryRecord, old, fields map[string]json.RawMessage) error {
	switch check {
	case delivery_stage.DesignReadiness:
		_, issues := next.designReadiness(path)
		return designReadinessError(issues)
	case delivery_stage.RequirementApproval:
		return next.checkDocumentApproval("requirement")
	case delivery_stage.DesignApproval:
		return next.checkDocumentApproval("design")
	case delivery_stage.PreparedRepositories:
		return next.checkPreparedRepositories()
	case delivery_stage.ControlGraph:
		return next.checkControlGraphEntry(path)
	case delivery_stage.SameTaskGraph:
		registered, _ := locateProject(path, "", previous)
		graphPath, _ := locateProject(path, "", next)
		if graphPath != registered {
			return fmt.Errorf("%s: cannot change the registered task graph during the transition", next.Status)
		}
		return nil
	case delivery_stage.TerminalTaskGraph:
		return next.checkTerminalTaskGraph(path)
	case delivery_stage.FinalValidationRound:
		return next.checkFinalValidationRound(fields)
	case delivery_stage.PreserveFinalAcceptance:
		// Historical closeouts may have no bound final round. Do not invent one during archive maintenance.
		if previous.checkFinalValidationRound(old) != nil {
			return nil
		}
		before, after := object(old["completion"]), object(fields["completion"])
		for _, key := range []string{"validation_round", "approval_id"} {
			if jsonString(before[key]) != jsonString(after[key]) {
				return fmt.Errorf("completed: reopen the delivery before replacing the final %s", key)
			}
		}
		// Keep the original accepted commit set even if the patch also replaces all supporting records.
		if err := next.checkFinalValidationRound(old); err != nil {
			return fmt.Errorf("completed: reopen the delivery before changing its final acceptance: %w", err)
		}
		return next.checkFinalValidationRound(fields)
	case delivery_stage.CloseoutRecords:
		return next.checkCloseoutRecords(path, fields)
	case delivery_stage.ActiveCorrection:
		for _, repair := range next.Corrections {
			if repair.ID != "" && repair.CancelledAt == "" && repair.SupersededBy == "" && !inactiveRecord(repair.Status) {
				return nil
			}
		}
		return fmt.Errorf("delivery_transition: cannot move from %q to %q", previous.Status, next.Status)
	default:
		return fmt.Errorf("delivery_transition: unknown evidence check %d", check)
	}
}

func (r deliveryRecord) checkDocumentApproval(kind string) error {
	doc := r.Documents[kind]
	if strings.TrimSpace(doc.Version) == "" || doc.ReviewStatus != "confirmed" || doc.ConfirmedVersion != doc.Version {
		return fmt.Errorf("%s: %s confirmation must match the current document version", r.Status, kind)
	}
	approved := func(a approvalRecord) bool { return a.Version == doc.Version && a.wholeStageApproval(kind) }
	if !slices.ContainsFunc(r.Approvals, approved) {
		return fmt.Errorf("%s: missing usable %s approval for document version %q", r.Status, kind, doc.Version)
	}
	if kind == "design" {
		required := r.Documents["requirement"].ConfirmedVersion
		if !slices.ContainsFunc(r.Approvals, func(a approvalRecord) bool {
			return approved(a) && a.RequirementVersion == required
		}) {
			return fmt.Errorf("%s: design requirement baseline must match confirmed requirement version %q", r.Status, required)
		}
	}
	return nil
}

// stageRepositories indexes the repositories that carry delivery changes.
func (r deliveryRecord) stageRepositories() (map[string]repositoryRecord, error) {
	repos := make(map[string]repositoryRecord)
	for _, repo := range r.Repositories {
		if !repo.carriesDeliveryChanges() {
			continue
		}
		id := repo.Alias
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("%s: repository requires an alias", r.Status)
		}
		if _, exists := repos[id]; exists {
			return nil, fmt.Errorf("%s: duplicate repository identifier %q", r.Status, id)
		}
		repos[id] = repo
	}
	if len(repos) == 0 {
		return nil, fmt.Errorf("%s: requires a registered repository for delivery changes", r.Status)
	}
	return repos, nil
}

// checkPreparedRepositories verifies the local checkout without modifying refs or fetching.
func (r deliveryRecord) checkPreparedRepositories() error {
	repos, err := r.stageRepositories()
	if err != nil {
		return err
	}
	var paths []string
	for _, id := range slices.Sorted(maps.Keys(repos)) {
		repo := repos[id]
		worktree := repo.Worktree
		root, ok := localGit(worktree, "rev-parse", "--show-toplevel")
		if !ok || !sameWorktree(worktree, strings.TrimSuffix(root, "\n")) ||
			slices.ContainsFunc(paths, func(path string) bool { return sameWorktree(path, worktree) }) {
			return fmt.Errorf("repos_ready: repository %q requires a unique Git worktree root", id)
		}
		paths = append(paths, worktree)
		ref, ok := localGit(worktree, "symbolic-ref", "-q", "HEAD")
		if repo.Branch == "" || !ok || strings.TrimSpace(ref) != "refs/heads/"+repo.Branch {
			return fmt.Errorf("repos_ready: repository %q is not on recorded branch %q", id, repo.Branch)
		}
		base := repo.BaseCommit
		head, ok := localGit(worktree, "rev-parse", "--verify", "HEAD")
		if !ok || !localCommit(worktree, base) || !containsCommit(worktree, base, strings.TrimSpace(head)) {
			return fmt.Errorf("repos_ready: repository %q HEAD does not contain its recorded baseline %q", id, base)
		}
	}
	return nil
}

// checkFinalValidationRound matches one explicitly selected passing round to the recorded revisions.
func (r deliveryRecord) checkFinalValidationRound(fields map[string]json.RawMessage) error {
	var completion struct {
		ValidationRound string `json:"validation_round"`
		ApprovalID      string `json:"approval_id"`
	}
	if json.Unmarshal(fields["completion"], &completion) != nil || strings.TrimSpace(completion.ValidationRound) == "" {
		return fmt.Errorf("completed: completion.validation_round must identify the final validation round")
	}
	var validation struct {
		Rounds []json.RawMessage `json:"rounds"`
	}
	if json.Unmarshal(fields["integration_validation"], &validation) != nil {
		return fmt.Errorf("completed: integration_validation.rounds is required")
	}
	var selected json.RawMessage
	for _, raw := range validation.Rounds {
		var round struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &round) != nil || round.ID != completion.ValidationRound {
			continue
		}
		if selected != nil {
			return fmt.Errorf("completed: duplicate validation round %q", round.ID)
		}
		selected = raw
	}
	var round struct {
		Result   string            `json:"result"`
		Evidence json.RawMessage   `json:"evidence"`
		Commits  map[string]string `json:"commits"`
	}
	if json.Unmarshal(selected, &round) != nil ||
		(round.Result != "passed" && round.Result != "passed_with_approved_deferral") || !hasEvidence(round.Evidence) {
		return fmt.Errorf("completed: final round %q must record a successful result and evidence", completion.ValidationRound)
	}
	repos, err := r.stageRepositories()
	if err != nil {
		return err
	}
	current := make(map[string]string, len(repos))
	for _, id := range slices.Sorted(maps.Keys(repos)) {
		commit := repos[id].DeliveryCommit
		if !fullObjectID(commit) {
			return fmt.Errorf("completed: repository %q requires a full delivery_commit", id)
		}
		current[id] = commit
	}
	if !maps.Equal(round.Commits, current) {
		return fmt.Errorf("completed: final round %q commits must match the current delivery revisions", completion.ValidationRound)
	}
	var count int
	var approval approvalRecord
	for _, a := range r.Approvals {
		if strings.TrimSpace(completion.ApprovalID) != "" && a.ID == completion.ApprovalID {
			count++
			approval = a
		}
	}
	var approvedCommits map[string]string
	if count != 1 || !approval.wholeStageApproval("completion") ||
		approval.ValidationRound != completion.ValidationRound ||
		json.Unmarshal(approval.Commits, &approvedCommits) != nil || !maps.Equal(approvedCommits, current) {
		return fmt.Errorf("completed: final approval must identify the final validation round and current delivery revisions")
	}
	return nil
}

func (r deliveryRecord) checkCloseoutRecords(path string, fields map[string]json.RawMessage) error {
	var report string
	if json.Unmarshal(fields["report"], &report) != nil || !hasDeliveryReport(path, report) {
		return fmt.Errorf("completed: report must point to a non-empty regular file inside the delivery directory")
	}
	graphPath, _ := locateProject(path, "", r)
	decisions, err := NewStore(graphPath).readDecisionLog()
	if err != nil {
		return err
	}
	if pending := r.pendingDecisions(decisions); len(pending) > 0 {
		return fmt.Errorf("completed: decision_pending: verify approval of decision %q", pending[0].ID)
	}
	return nil
}

// checkTerminalTaskGraph checks the graph under the same delivery lock as task writers.
func (next deliveryRecord) checkTerminalTaskGraph(path string) error {
	graphPath, _ := locateProject(path, "", next)
	project, err := loadDeliveryGraph(graphPath)
	if err != nil {
		return fmt.Errorf("%s: %w", next.Status, err)
	}
	if len(project.Tasks) == 0 {
		return fmt.Errorf("%s: task graph must contain a non-empty task list", next.Status)
	}
	if issues := checkGraph(next.Name, project); len(issues) != 0 {
		return fmt.Errorf("%s: %s: %s", next.Status, issues[0].Code, issues[0].Message)
	}
	for _, task := range project.Tasks {
		if task.Status == "pending" || task.Status == "claimed" {
			return fmt.Errorf("%s: task %q is still %s", next.Status, task.ID, task.Status)
		}
	}
	if next.Status == "completed" {
		// Only revisions present in the final acceptance commit set can cover tasks.
		next.Repositories = slices.DeleteFunc(slices.Clone(next.Repositories), func(repo repositoryRecord) bool {
			return !repo.carriesDeliveryChanges()
		})
		// A repository can be in the acceptance set even when all of its tasks were skipped.
		if err := next.checkChangedPointers(deliveryRecord{}); err != nil {
			return err
		}
	}
	for _, task := range project.Tasks {
		if task.Status == "completed" {
			revision := readRevision(task, project.Tasks, next)
			if revision.ConsumeCommit == "" {
				return fmt.Errorf("%s: task %q: %s: %s", next.Status, task.ID, revision.NextAction, revision.Detail)
			}
			if next.Status == "completed" && revision.DeliveryCommit == "" {
				return fmt.Errorf("%s: task %q has no registered delivery_commit for its worktree", next.Status, task.ID)
			}
		}
	}
	return nil
}

func loadDeliveryGraph(path string) (*Project, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("requires a readable task graph at %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("requires a regular task graph file at %s", path)
	}
	return NewStore(path).Load()
}

// writeStageHistory preserves the prior prefix and generates the actual event within the locked update.
func writeStageHistory(previous, next deliveryRecord, old, fields map[string]json.RawMessage, creating bool, at time.Time) error {
	if !creating && previous.Status == next.Status && bytes.Equal(old["history"], fields["history"]) {
		return nil
	}
	var history, proposed []json.RawMessage
	for _, input := range []struct {
		raw  json.RawMessage
		dest *[]json.RawMessage
	}{{old["history"], &history}, {fields["history"], &proposed}} {
		if len(input.raw) > 0 {
			if err := json.Unmarshal(input.raw, input.dest); err != nil {
				return fmt.Errorf("delivery_history: %w", err)
			}
		}
	}
	if !creating && previous.Status == next.Status {
		if len(history) != len(proposed) || !sameHistory(history, proposed) {
			return fmt.Errorf("delivery_history: cannot edit history without a stage transition")
		}
		if raw, exists := old["history"]; exists {
			fields["history"] = raw
		} else {
			delete(fields, "history")
		}
		return nil
	}
	if len(proposed) != len(history)+1 || !sameHistory(history, proposed[:len(proposed)-1]) {
		return fmt.Errorf("delivery_history: preserve existing history and supply one entry with reason and evidence")
	}
	var entry map[string]json.RawMessage
	if err := json.Unmarshal(proposed[len(history)], &entry); err != nil {
		return fmt.Errorf("delivery_history: %w", err)
	}
	var reason string
	if json.Unmarshal(entry["reason"], &reason) != nil || strings.TrimSpace(reason) == "" || !hasEvidence(entry["evidence"]) {
		return fmt.Errorf("delivery_history: transition reason and evidence are required")
	}
	setJSON(entry, "id", fmt.Sprintf("s%d", len(history)))
	delete(entry, "approval_id")
	delete(entry, "review_candidate")
	now, _ := json.Marshal(at.Format(time.RFC3339Nano))
	entry["from"] = json.RawMessage("null")
	if creating {
		fields["created_at"] = now
	} else {
		entry["from"], _ = json.Marshal(previous.Status)
	}
	entry["to"], _ = json.Marshal(next.Status)
	entry["at"] = now
	event, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	fields["history"], err = json.Marshal(append(history, event))
	fields["updated_at"] = now
	return err
}

func sameHistory(old, next []json.RawMessage) bool {
	for i, left := range old {
		if bytes.Equal(left, next[i]) {
			continue
		}
		var a, b any
		da, db := json.NewDecoder(bytes.NewReader(left)), json.NewDecoder(bytes.NewReader(next[i]))
		da.UseNumber()
		db.UseNumber()
		if da.Decode(&a) != nil || db.Decode(&b) != nil || !reflect.DeepEqual(a, b) {
			return false
		}
	}
	return true
}
