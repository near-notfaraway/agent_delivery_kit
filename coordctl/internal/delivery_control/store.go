package delivery_control

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"
)

type Store struct {
	path string
}

type Project struct {
	Version int    `json:"version"`
	Name    string `json:"name"`
	Tasks   []Task `json:"tasks"`
}

type Task struct {
	ID                  string      `json:"id"`
	Repo                string      `json:"repo"`
	Title               string      `json:"title,omitempty"`
	Objective           string      `json:"objective,omitempty"`
	Acceptance          []string    `json:"acceptance,omitempty"`
	HandoffRequirements []string    `json:"handoff_requirements,omitempty"`
	Status              string      `json:"status"`
	DependsOn           []string    `json:"depends_on"`
	Owner               string      `json:"owner,omitempty"`
	Result              *Completion `json:"result,omitempty"`
	Resolution          string      `json:"resolution,omitempty"`
}

type Completion struct {
	Commit     string   `json:"commit"`
	Validation []string `json:"validation"`
	Handoff    string   `json:"handoff"`
}

type Decision struct {
	ID            string `json:"id"`
	TaskID        string `json:"task_id"`
	Original      string `json:"original"`
	Problem       string `json:"problem"`
	Choice        string `json:"choice"`
	NeedsApproval bool   `json:"needs_approval"`
}

type Summary struct {
	Counts map[string]int `json:"counts"`
	Ready  []string       `json:"ready"`
}

type TaskContext struct {
	Task         Task   `json:"task"`
	Dependencies []Task `json:"dependencies"`
}

func NewStore(path string) *Store {
	// A graph file alias must use the target's decision log and locks.
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return &Store{path: path}
}

func (s *Store) Load() (*Project, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil, err
	}
	var project Project
	if err := json.Unmarshal(data, &project); err != nil {
		return nil, err
	}
	return &project, nil
}

// Summary reports pending tasks whose dependencies and worktree are available.
func (s *Store) Summary() (Summary, error) {
	project, err := s.Load()
	if err != nil {
		return Summary{}, err
	}

	statusByID := make(map[string]string, len(project.Tasks))
	for _, task := range project.Tasks {
		statusByID[task.ID] = task.Status
	}

	summary := Summary{Counts: make(map[string]int), Ready: []string{}}
	for _, task := range project.Tasks {
		summary.Counts[task.Status]++
		if task.Status != "pending" {
			continue
		}
		ready := true
		for _, dependencyID := range task.DependsOn {
			status, ok := statusByID[dependencyID]
			if !ok || (status != "completed" && status != "skipped") {
				ready = false
				break
			}
		}
		if !ready {
			continue
		}
		occupant, err := s.worktreeOccupant(task, project.Tasks)
		if err != nil {
			return Summary{}, err
		}
		if occupant == "" {
			summary.Ready = append(summary.Ready, task.ID)
		}
	}
	return summary, nil
}

func (s *Store) Context(taskID string) (TaskContext, error) {
	project, err := s.Load()
	if err != nil {
		return TaskContext{}, err
	}
	tasksByID := make(map[string]Task, len(project.Tasks))
	for _, task := range project.Tasks {
		tasksByID[task.ID] = task
	}
	task, ok := tasksByID[taskID]
	if !ok {
		return TaskContext{}, fmt.Errorf("task %q not found", taskID)
	}
	context := TaskContext{Task: task}
	for _, dependencyID := range task.DependsOn {
		dependency, ok := tasksByID[dependencyID]
		if !ok {
			return TaskContext{}, fmt.Errorf("task %q depends on unknown task %q", taskID, dependencyID)
		}
		context.Dependencies = append(context.Dependencies, dependency)
	}
	return context, nil
}

// Check inputs under the record lock, including repairs started after claim.
func (r deliveryRecord) checkTaskInputs(task Task, tasks []Task) error {
	if len(task.DependsOn) == 0 {
		return nil
	}
	index := make(map[string]Task, len(tasks))
	for _, t := range tasks {
		index[t.ID] = t
	}
	for _, id := range task.DependsOn {
		dep, ok := index[id]
		if !ok {
			return fmt.Errorf("task %q depends on unknown task %q", task.ID, id)
		}
		switch dep.Status {
		case "skipped":
		case "completed":
			if rev := readRevision(dep, tasks, r); rev.ConsumeCommit == "" {
				return fmt.Errorf("task %q: dependency_revision_unavailable: %s: %s", task.ID, id, rev.Detail)
			}
		default:
			return fmt.Errorf("task %q dependency %q has status %q", task.ID, id, dep.Status)
		}
	}
	return nil
}

// Claim checks current delivery conditions before reserving the task and worktree.
func (s *Store) Claim(taskID, owner, deliveryPath string) error {
	return s.withTaskRecords(deliveryPath, func(s *Store, record deliveryRecord) error {
		project, err := s.Load()
		if err != nil {
			return err
		}
		for i := range project.Tasks {
			if project.Tasks[i].ID != taskID {
				continue
			}
			if project.Tasks[i].Status != "pending" {
				return fmt.Errorf("task %q has status %q and cannot be claimed", taskID, project.Tasks[i].Status)
			}
			task := &project.Tasks[i]
			if err := record.taskScopeError(*task); err != nil {
				return err
			}
			if err := s.checkTaskDecisions(*task, project, record); err != nil {
				return err
			}
			if err := record.checkTaskInputs(*task, project.Tasks); err != nil {
				return err
			}
			occupant, err := s.worktreeOccupant(*task, project.Tasks)
			if err != nil {
				return err
			}
			if occupant != "" {
				return fmt.Errorf("task %q worktree %q is already claimed by task %q", taskID, task.Repo, occupant)
			}
			return s.patchTask(i, map[string]any{"status": "claimed", "owner": owner})
		}
		return fmt.Errorf("task %q not found", taskID)
	})
}

// Complete saves the first result and accepts exact retries without rewriting it.
func (s *Store) Complete(taskID, owner string, completion Completion, deliveryPath string) error {
	if completion.Commit == "" {
		return fmt.Errorf("completion commit is required")
	}
	if len(completion.Validation) == 0 {
		return fmt.Errorf("completion validation evidence is required")
	}
	if completion.Handoff == "" {
		return fmt.Errorf("completion handoff is required")
	}
	return s.withTaskRecords(deliveryPath, func(s *Store, record deliveryRecord) error {
		project, err := s.Load()
		if err != nil {
			return err
		}
		for i := range project.Tasks {
			task := &project.Tasks[i]
			if task.ID != taskID {
				continue
			}
			if task.Owner != owner {
				return fmt.Errorf("task %q is owned by %q", taskID, task.Owner)
			}
			if task.Status == "completed" {
				result := task.Result
				if result != nil && result.Commit == completion.Commit && result.Handoff == completion.Handoff && slices.Equal(result.Validation, completion.Validation) {
					return nil
				}
				return fmt.Errorf("task %q is already completed with different evidence", taskID)
			}
			if task.Status != "claimed" {
				return fmt.Errorf("task %q has status %q and cannot be completed", taskID, task.Status)
			}
			if err := s.checkTaskDecisions(*task, project, record); err != nil {
				return err
			}
			if err := record.checkTaskInputs(*task, project.Tasks); err != nil {
				return err
			}
			if err := record.checkCompletionCommit(*task, completion.Commit); err != nil {
				return err
			}
			return s.patchTask(i, map[string]any{"status": "completed", "result": completion})
		}
		return fmt.Errorf("task %q not found", taskID)
	})
}

// Skip preserves conditional-task semantics while checking pending decisions.
func (s *Store) Skip(taskID, reason, deliveryPath string) error {
	if reason == "" {
		return fmt.Errorf("skip reason is required")
	}
	return s.withTaskRecords(deliveryPath, func(s *Store, record deliveryRecord) error {
		project, err := s.Load()
		if err != nil {
			return err
		}
		for i := range project.Tasks {
			if project.Tasks[i].ID != taskID {
				continue
			}
			if project.Tasks[i].Status != "pending" {
				return fmt.Errorf("task %q has status %q and cannot be skipped", taskID, project.Tasks[i].Status)
			}
			if err := s.checkTaskDecisions(project.Tasks[i], project, record); err != nil {
				return err
			}
			return s.patchTask(i, map[string]any{"status": "skipped", "resolution": reason})
		}
		return fmt.Errorf("task %q not found", taskID)
	})
}

// worktreeOccupant compares directory identity so symlink aliases share occupancy.
func (s *Store) worktreeOccupant(task Task, tasks []Task) (string, error) {
	if task.Repo == "" {
		return "", nil
	}
	path := s.worktreePath(task.Repo)
	for _, other := range tasks {
		if other.Status != "claimed" || other.Repo == "" {
			continue
		}
		otherPath := s.worktreePath(other.Repo)
		if path == otherPath {
			return other.ID, nil
		}
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		otherInfo, err := os.Stat(otherPath)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if os.SameFile(info, otherInfo) {
			return other.ID, nil
		}
	}
	return "", nil
}

func (s *Store) worktreePath(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	// Let the OS resolve parent components after following symlinks.
	return filepath.Dir(s.path) + string(os.PathSeparator) + path
}

func (s *Store) patchTask(index int, fields map[string]any) error {
	data, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return s.writeTask(index, data)
}

// AddDecision appends a decision once, preserving previous records byte for byte.
func (s *Store) AddDecision(decision Decision, deliveryPath string) error {
	return s.withTaskRecords(deliveryPath, func(s *Store, record deliveryRecord) error {
		path := filepath.Join(filepath.Dir(s.path), "decisions.jsonl")
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		found := false
		for i, line := range bytes.Split(data, []byte{'\n'}) {
			if len(bytes.TrimSpace(line)) == 0 {
				continue
			}
			var existing Decision
			if err := json.Unmarshal(line, &existing); err != nil {
				return fmt.Errorf("read %s line %d: %w", path, i+1, err)
			}
			if existing.ID != decision.ID {
				continue
			}
			if existing != decision {
				return fmt.Errorf("decision %q already exists with different content", decision.ID)
			}
			found = true
		}
		if found {
			return nil
		}
		if record.Status == "completed" || record.Control.State == "archived" {
			return fmt.Errorf("delivery_stage: cannot add decisions to a completed or archived delivery")
		}
		encoded, err := json.Marshal(decision)
		if err != nil {
			return err
		}
		if len(data) != 0 && data[len(data)-1] != '\n' {
			data = append(data, '\n')
		}
		return writeAtomic(path, append(append(data, encoded...), '\n'))
	})
}

func withLock(path string, action func() error) error {
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) //nolint:errcheck
	return action()
}

// writeAtomic replaces a control file after its new contents are safely staged.
func writeAtomic(path string, data []byte) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), ".coordctl-*.tmp")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryPath, path)
}
