package delivery_control

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"example.com/agent_delivery_kit/coordctl/internal/delivery_stage"
)

// withTaskRecords holds delivery, decision and project locks through the state write.
func (s *Store) withTaskRecords(deliveryPath string, action func(*Store, deliveryRecord) error) error {
	if deliveryPath == "" {
		return fmt.Errorf("delivery path is required")
	}
	deliveryPath, err := canonicalDeliveryPath(deliveryPath)
	if err != nil {
		return err
	}
	projectPath, err := filepath.EvalSymlinks(s.path)
	if err != nil {
		return err
	}
	return withLock(deliveryPath, func() error {
		var record deliveryRecord
		if err := readJSONFile(deliveryPath, &record); err != nil {
			return err
		}
		if err := record.checkFormat(); err != nil {
			return fmt.Errorf("delivery %s: %w", deliveryPath, err)
		}
		if record.Status == "" {
			return fmt.Errorf("delivery %s is missing status", deliveryPath)
		}
		registered, _ := locateProject(deliveryPath, "", record)
		expected, err := os.Stat(registered)
		if err != nil {
			return fmt.Errorf("locate registered task graph %s: %w", registered, err)
		}
		actual, err := os.Stat(projectPath)
		if err != nil {
			return err
		}
		if !os.SameFile(expected, actual) {
			return fmt.Errorf("delivery %s does not register task graph %s", deliveryPath, projectPath)
		}
		// Always use the registered target's directory for the shared decision log.
		projectPath, err := filepath.EvalSymlinks(registered)
		if err != nil {
			return err
		}
		store := NewStore(projectPath)
		record.deliveryPath = deliveryPath
		return withLock(filepath.Join(filepath.Dir(projectPath), "decisions.jsonl"), func() error {
			return withLock(projectPath, func() error {
				return action(store, record)
			})
		})
	})
}

// pendingDecisions uses the same recorded approval validity for diagnostics and writes.
func (r deliveryRecord) pendingDecisions(decisions []Decision) []Decision {
	var pending []Decision
	for _, decision := range decisions {
		if decision.NeedsApproval && !slices.ContainsFunc(r.Approvals, func(a approvalRecord) bool {
			return a.DecisionID == decision.ID && a.usable()
		}) {
			pending = append(pending, decision)
		}
	}
	return pending
}

func (r deliveryRecord) taskWriteStageError() error {
	if r.Control.State == "archived" {
		return fmt.Errorf("delivery_stage: task control is archived")
	}
	if !delivery_stage.AllowsTaskWrites(r.Status) {
		return fmt.Errorf("delivery_stage: delivery is in stage %s", r.Status)
	}
	return nil
}

func (r deliveryRecord) taskScopeError(task Task) error {
	for _, repo := range r.Repositories {
		if sameWorktree(task.Repo, repo.Worktree) && !repo.carriesDeliveryChanges() {
			return fmt.Errorf("task %q: repository %q has role %q and is not writable", task.ID, repo.Alias, repo.Role)
		}
	}
	return nil
}

// checkTaskDecisions checks current design, blockers and decisions before task writes.
func (s *Store) checkTaskDecisions(task Task, project *Project, record deliveryRecord) error {
	if record.Name != "" && record.Name != project.Name {
		return fmt.Errorf("delivery %q does not match task graph %q", record.Name, project.Name)
	}
	decisions, err := s.readDecisionLog()
	if err != nil {
		return err
	}
	for _, decision := range record.pendingDecisions(decisions) {
		if decision.TaskID == task.ID || slices.Contains(task.DependsOn, decision.TaskID) {
			return fmt.Errorf("task %q: decision_pending: verify approval of decision %q", task.ID, decision.ID)
		}
	}
	_, issues := record.designReadinessForTask(record.deliveryPath, task.ID)
	if err := designReadinessError(issues); err != nil {
		return err
	}
	if err := record.taskWriteStageError(); err != nil {
		return err
	}
	if issues := record.taskBlockerIssues(task.ID); len(issues) != 0 {
		return fmt.Errorf("%s: %s", issues[0].Code, issues[0].Message)
	}
	return nil
}
