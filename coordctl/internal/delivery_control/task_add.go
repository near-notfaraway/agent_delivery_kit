package delivery_control

import (
	"encoding/json"
	"fmt"
	"strings"

	"example.com/agent_delivery_kit/coordctl/internal/delivery_stage"
)

// AddTask appends a pending task under the same locks as claim and complete.
func (s *Store) AddTask(deliveryPath string, data []byte) (string, error) {
	var task Task
	if err := json.Unmarshal(data, &task); err != nil {
		return "", fmt.Errorf("read task: %w", err)
	}
	if task.Status != "pending" || task.Owner != "" || task.Result != nil || task.Resolution != "" {
		return "", fmt.Errorf("new task must be pending without owner, result, or resolution")
	}
	err := s.withTaskRecords(deliveryPath, func(store *Store, record deliveryRecord) error {
		if !delivery_stage.AllowsTaskWrites(record.Status) {
			return fmt.Errorf("delivery_stage: delivery is in stage %s", record.Status)
		}
		project, err := store.Load()
		if err != nil {
			return err
		}
		project.Tasks = append(project.Tasks, task)
		if issues := checkGraph(record.Name, project); len(issues) != 0 {
			return fmt.Errorf("%s: %s", issues[0].Code, issues[0].Message)
		}
		if err := record.checkRegisteredWorktree(task); err != nil {
			return err
		}
		return store.appendTask(task)
	})
	if err != nil {
		return "", err
	}
	return task.ID, nil
}

func (r deliveryRecord) checkRegisteredWorktree(task Task) error {
	matches := 0
	for _, repo := range r.Repositories {
		path := repo.Worktree
		if path == "" {
			path = repo.WorktreePath
		}
		if sameWorktree(task.Repo, path) {
			matches++
		}
	}
	if matches != 1 {
		return fmt.Errorf("task %q must match exactly one registered worktree", task.ID)
	}
	root, ok := localGit(task.Repo, "rev-parse", "--show-toplevel")
	if !ok || !sameWorktree(task.Repo, strings.TrimSuffix(root, "\n")) {
		return fmt.Errorf("task %q path must be the root of a Git worktree", task.ID)
	}
	return nil
}

// Keep existing graph and task fields, including fields unknown to this CLI.
func (s *Store) appendTask(task Task) error {
	var graph map[string]json.RawMessage
	if err := readJSONFile(s.path, &graph); err != nil {
		return err
	}
	var tasks []json.RawMessage
	if err := json.Unmarshal(graph["tasks"], &tasks); err != nil {
		return err
	}
	newTask, err := json.Marshal(task)
	if err != nil {
		return err
	}
	graph["tasks"], err = json.Marshal(append(tasks, newTask))
	if err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(graph, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(s.path, append(encoded, '\n'))
}
