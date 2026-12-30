package delivery_control

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"example.com/agent_delivery_kit/coordctl/internal/delivery_stage"
)

// DeliveryStatus is a read-only view of the recorded delivery and task graph.
type DeliveryStatus struct {
	Name               string           `json:"name"`                           // Delivery identity.
	Stage              string           `json:"stage"`                          // Recorded delivery phase.
	ResumeStage        string           `json:"resume_stage,omitempty"`         // Recorded phase to resume.
	Job                string           `json:"job,omitempty"`                  // Task graph path, when present or configured.
	Ready              []string         `json:"ready"`                          // Pending tasks with no detected blockers.
	Tasks              []taskStatus     `json:"tasks"`                          // Task states and scheduling reasons.
	Blockers           []blockerRecord  `json:"blockers"`                       // Unresolved recorded blockers.
	PendingDocuments   []documentStatus `json:"pending_documents"`              // Documents waiting for review or confirmation.
	PendingDecisions   []Decision       `json:"pending_decisions"`              // Decisions without a usable approval record.
	GraphIssues        []statusIssue    `json:"graph_issues"`                   // Issues that make the graph unsafe to schedule.
	Revisions          []revisionStatus `json:"revisions"`                      // Historical and current revisions by completed task.
	DesignChecksSHA256 string           `json:"design_checks_sha256,omitempty"` // Digest to bind independent feasibility review.
	DesignCheckIssues  []statusIssue    `json:"design_check_issues"`            // Missing or stale feasibility evidence.
}

// deliveryRecord holds the subset of delivery.json used by status.
type deliveryRecord struct {
	Version      int                       `json:"schema_version"`   // Overall record schema version.
	FormatMarker json.RawMessage           `json:"dashboard_format"` // Detected only to reject records with a second version field.
	Name         string                    `json:"name"`             // Delivery identity.
	Status       string                    `json:"status"`           // Recorded delivery phase.
	ResumeStatus string                    `json:"resume_status"`    // Phase to resume after a blocker.
	Control      controlLocation           `json:"control"`          // Recorded task graph location.
	Documents    map[string]documentStatus `json:"documents"`        // Document version and review states.
	Blockers     []blockerRecord           `json:"blockers"`         // Recorded blockers including resolved entries.
	Approvals    []approvalRecord          `json:"approvals"`        // Evidence references for recorded approvals.
	Repositories []repositoryRecord        `json:"repositories"`     // Worktree and delivery commit records.
	Corrections  []correctionRecord        `json:"corrections"`      // Repairs that can change a delivered revision.
	DesignChecks json.RawMessage           `json:"design_checks"`    // Version-bound feasibility checklist.
	deliveryPath string                    // Canonical path while holding task locks.
}

const deliverySchemaVersion = 2

// checkFormat rejects records that do not use the single current schema marker.
func (r deliveryRecord) checkFormat() error {
	if r.Version != deliverySchemaVersion || len(r.FormatMarker) != 0 {
		return fmt.Errorf("unsupported delivery format: expected schema_version %d without dashboard_format", deliverySchemaVersion)
	}
	return nil
}

// controlLocation locates task control files.
type controlLocation struct {
	State string `json:"state,omitempty"` // Control state.
	Job   string `json:"job"`             // Explicit task graph path.
}

// documentStatus exposes recorded review information without inferring approval.
type documentStatus struct {
	Kind             string `json:"kind,omitempty"`              // Requirement or design.
	Path             string `json:"path,omitempty"`              // Document path.
	Version          string `json:"version,omitempty"`           // Current document version.
	ReviewStatus     string `json:"review_status"`               // Recorded review state.
	ConfirmedVersion string `json:"confirmed_version,omitempty"` // Most recent recorded confirmed version.
}

// blockerRecord identifies the work covered by a recorded blocker.
type blockerRecord struct {
	ID              string   `json:"id"`                          // Blocker identity.
	Stage           string   `json:"stage,omitempty"`             // Design prerequisite when set to design.
	Reason          string   `json:"reason"`                      // Recorded explanation.
	TaskIDs         []string `json:"task_ids,omitempty"`          // Tasks in scope, if specified.
	ResolvedTaskIDs []string `json:"resolved_task_ids,omitempty"` // Tasks already cleared within the blocker.
	Unblock         string   `json:"unblock_condition,omitempty"` // Recorded condition for resuming.
	ResolvedAt      string   `json:"resolved_at,omitempty"`       // Whole blocker resolution time.
}

// approvalRecord identifies the evidence and scope of a recorded approval.
type approvalRecord struct {
	ID                 string          `json:"id"`                  // Stable approval reference.
	Stage              string          `json:"stage"`               // Approval stage.
	Version            string          `json:"version"`             // Approved document version.
	RequirementVersion string          `json:"requirement_version"` // Requirement basis of a design approval.
	ValidationRound    string          `json:"validation_round"`    // Round covered by a final approval.
	Commits            json.RawMessage `json:"commits"`             // Historical approvals may use other shapes.
	DesignCheckIDs     []string        `json:"design_check_ids"`    // Explicitly deferred feasibility checks.
	DecisionID         string          `json:"decision_id"`         // Decision covered by the approval.
	CorrectionID       string          `json:"correction_id"`       // Correction covered by the approval.
	TaskIDs            []string        `json:"task_ids"`            // Tasks covered by a scoped approval.
	Reviewer           string          `json:"reviewer"`            // Recorded reviewer.
	At                 string          `json:"at"`                  // Evidence timestamp.
	Evidence           json.RawMessage `json:"evidence"`            // Legacy records use strings or lists.
	Status             string          `json:"status"`              // Recorded validity state.
	SupersededAt       string          `json:"superseded_at"`       // Time approval stopped applying.
	SupersededBy       string          `json:"superseded_by"`       // Replacement approval.
}

// usable checks whether the record can be referenced, without authenticating it.
func (a approvalRecord) usable() bool {
	return a.Reviewer != "" && a.At != "" && hasEvidence(a.Evidence) &&
		a.SupersededAt == "" && a.SupersededBy == "" && !inactiveRecord(a.Status) &&
		!slices.Contains([]string{"pending", "awaiting_review", "awaiting_approval", "awaiting_confirmation"}, a.Status)
}

func (a approvalRecord) wholeStageApproval(stage string) bool {
	_, err := time.Parse(time.RFC3339, a.At)
	return a.Stage == stage && a.DecisionID == "" && a.CorrectionID == "" &&
		len(a.TaskIDs) == 0 && len(a.DesignCheckIDs) == 0 && strings.TrimSpace(a.Reviewer) != "" && err == nil && a.usable()
}

// taskStatus shows each task and the conditions that currently prevent dispatch.
type taskStatus struct {
	ID        string        `json:"id"`                   // Task identity.
	State     string        `json:"status"`               // Recorded task state.
	Owner     string        `json:"owner,omitempty"`      // Persistent owner, if claimed.
	Worktree  string        `json:"worktree"`             // Worktree recorded in the task graph.
	DependsOn []string      `json:"depends_on,omitempty"` // Direct prerequisites.
	BlockedBy []statusIssue `json:"blocked_by,omitempty"` // Detected reasons to withhold scheduling.
}

// statusIssue pairs a stable code with a message suited for handoff.
type statusIssue struct {
	Code    string `json:"code"`    // Stable issue identifier.
	Message string `json:"message"` // Context and suggested inspection.
}

// ReadDeliveryStatus reads existing records and verifies local facts without writing.
func ReadDeliveryStatus(deliveryPath, projectPath string) (DeliveryStatus, error) {
	var err error
	deliveryPath, err = canonicalDeliveryPath(deliveryPath)
	if err != nil {
		return DeliveryStatus{}, err
	}
	var record deliveryRecord
	if err := readJSONFile(deliveryPath, &record); err != nil {
		return DeliveryStatus{}, err
	}
	if err := record.checkFormat(); err != nil {
		return DeliveryStatus{}, fmt.Errorf("%s: %w", deliveryPath, err)
	}
	if record.Status == "" {
		return DeliveryStatus{}, fmt.Errorf("%s: missing delivery status", deliveryPath)
	}
	record.deliveryPath = deliveryPath
	status := record.statusOverview()
	status.DesignChecksSHA256, status.DesignCheckIssues = record.designReadiness(deliveryPath)
	projectPath, required := locateProject(deliveryPath, projectPath, record)
	store := NewStore(projectPath)
	project, err := store.Load()
	if errors.Is(err, os.ErrNotExist) {
		if required {
			status.Job = projectPath
			status.GraphIssues = append(status.GraphIssues, statusIssue{"missing_project", "locate the recorded task graph or supply --job: " + projectPath})
		}
		return status, nil
	}
	if err != nil {
		return DeliveryStatus{}, fmt.Errorf("load task graph %s: %w", projectPath, err)
	}
	status.Job = projectPath
	status.GraphIssues = checkGraph(record.Name, project)
	if len(status.GraphIssues) != 0 {
		return status, nil
	}
	decisions, err := store.readDecisionLog()
	if err != nil {
		return DeliveryStatus{}, err
	}
	status.PendingDecisions = append(status.PendingDecisions, record.pendingDecisions(decisions)...)
	status.readTasks(store, project, record)
	return status, nil
}

// statusOverview extracts the recorded stage, document review and blocker facts.
func (r deliveryRecord) statusOverview() DeliveryStatus {
	status := DeliveryStatus{
		Name: r.Name, Stage: r.Status, ResumeStage: r.ResumeStatus,
		Ready: []string{}, Tasks: []taskStatus{}, Blockers: []blockerRecord{},
		PendingDocuments: []documentStatus{}, PendingDecisions: []Decision{},
		GraphIssues: []statusIssue{}, Revisions: []revisionStatus{},
	}
	for _, kind := range []string{"requirement", "design"} {
		doc := r.Documents[kind]
		if slices.Contains([]string{"clarifying", "awaiting_review", "awaiting_confirmation"}, doc.ReviewStatus) {
			doc.Kind = kind
			status.PendingDocuments = append(status.PendingDocuments, doc)
		}
	}
	for _, blocker := range r.Blockers {
		if blocker.ResolvedAt == "" {
			status.Blockers = append(status.Blockers, blocker)
		}
	}
	return status
}

// locateProject selects the explicit path or the canonical task graph location.
func locateProject(deliveryPath, override string, record deliveryRecord) (string, bool) {
	if override != "" {
		return override, true
	}
	dir := filepath.Dir(deliveryPath)
	if job := record.Control.Job; job != "" {
		return relativeTo(dir, job), true
	}
	expected := delivery_stage.ExpectsTaskGraph(record.Status, record.ResumeStatus)
	return filepath.Join(dir, "control", "job.json"), expected
}

func relativeTo(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

func readJSONFile(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

// checkGraph rejects structural errors before deriving ready tasks.
func checkGraph(name string, project *Project) []statusIssue {
	issues := []statusIssue{}
	if project.Version != 1 {
		issues = append(issues, statusIssue{"unsupported_project_version", fmt.Sprintf("expected task graph version 1, got %d", project.Version)})
	}
	if name != "" && project.Name != name {
		issues = append(issues, statusIssue{"delivery_name_mismatch", fmt.Sprintf("task graph %q does not match delivery %q", project.Name, name)})
	}
	tasks := make(map[string]Task, len(project.Tasks))
	for _, task := range project.Tasks {
		_, exists := tasks[task.ID]
		switch {
		case strings.TrimSpace(task.ID) == "":
			issues = append(issues, statusIssue{"empty_task_id", "task ID must not be empty"})
		case exists:
			issues = append(issues, statusIssue{"duplicate_task_id", fmt.Sprintf("task %q appears more than once", task.ID)})
		default:
			tasks[task.ID] = task
		}
		if !filepath.IsAbs(task.Repo) {
			issues = append(issues, statusIssue{"invalid_worktree_path", fmt.Sprintf("task %q requires an absolute worktree path", task.ID)})
		}
		if !slices.Contains([]string{"pending", "claimed", "completed", "skipped"}, task.Status) {
			issues = append(issues, statusIssue{"unknown_task_status", fmt.Sprintf("task %q has status %q", task.ID, task.Status)})
		}
	}
	for _, task := range project.Tasks {
		for _, id := range task.DependsOn {
			if _, ok := tasks[id]; !ok {
				issues = append(issues, statusIssue{"unknown_dependency", fmt.Sprintf("task %q depends on missing task %q", task.ID, id)})
			}
		}
	}
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visit func(string) bool
	visit = func(id string) bool {
		if visiting[id] {
			return true
		}
		if visited[id] {
			return false
		}
		visiting[id] = true
		for _, dep := range tasks[id].DependsOn {
			if visit(dep) {
				return true
			}
		}
		delete(visiting, id)
		visited[id] = true
		return false
	}
	for _, task := range project.Tasks {
		if visit(task.ID) {
			issues = append(issues, statusIssue{"dependency_cycle", fmt.Sprintf("task %q has a cyclic dependency", task.ID)})
			break
		}
	}
	return issues
}

// readTasks computes worktree, dependency and recorded approval blockers per task.
func (s *DeliveryStatus) readTasks(store *Store, project *Project, record deliveryRecord) {
	states := make(map[string]string, len(project.Tasks))
	revisions := make(map[string]revisionStatus)
	for _, task := range project.Tasks {
		states[task.ID] = task.Status
		if task.Status == "completed" {
			revision := readRevision(task, project.Tasks, record)
			revisions[task.ID] = revision
			s.Revisions = append(s.Revisions, revision)
		}
	}
	for _, task := range project.Tasks {
		view := taskStatus{ID: task.ID, State: task.Status, Owner: task.Owner, Worktree: task.Repo, DependsOn: task.DependsOn}
		if task.Status == "pending" || task.Status == "claimed" {
			view.BlockedBy = s.taskIssues(store, task, project.Tasks, states, revisions, record)
		}
		if task.Status == "pending" && len(view.BlockedBy) == 0 {
			s.Ready = append(s.Ready, task.ID)
		}
		s.Tasks = append(s.Tasks, view)
	}
}

// taskIssues explains why an individual task cannot be dispatched or resumed.
func (s *DeliveryStatus) taskIssues(store *Store, task Task, tasks []Task, states map[string]string, revisions map[string]revisionStatus, record deliveryRecord) []statusIssue {
	_, issues := record.designReadinessForTask(record.deliveryPath, task.ID)
	if err := record.taskWriteStageError(); err != nil {
		issues = append(issues, statusIssue{"delivery_stage", err.Error()})
	}
	if err := record.taskScopeError(task); err != nil {
		issues = append(issues, statusIssue{"repository_not_writable", err.Error()})
	}
	if info, err := os.Stat(task.Repo); err != nil || !info.IsDir() {
		issues = append(issues, statusIssue{"worktree_unavailable", "inspect the recorded worktree: " + task.Repo})
	} else if task.Status == "pending" {
		occupant, err := store.worktreeOccupant(task, tasks)
		if err != nil {
			issues = append(issues, statusIssue{"worktree_unavailable", err.Error()})
		} else if occupant != "" {
			issues = append(issues, statusIssue{"worktree_occupied", "worktree is already claimed by task " + occupant})
		}
	}
	for _, id := range task.DependsOn {
		switch states[id] {
		case "completed":
			if revisions[id].ConsumeCommit == "" {
				issues = append(issues, statusIssue{"dependency_revision_unavailable", "reconcile the recorded revision for " + id})
			}
		case "skipped":
		default:
			issues = append(issues, statusIssue{"dependency_incomplete", "wait for task " + id})
		}
	}
	issues = append(issues, record.taskBlockerIssues(task.ID)...)
	for _, decision := range s.PendingDecisions {
		if decision.TaskID == task.ID || slices.Contains(task.DependsOn, decision.TaskID) {
			issues = append(issues, statusIssue{"decision_pending", "verify approval of decision " + decision.ID})
		}
	}
	return issues
}
