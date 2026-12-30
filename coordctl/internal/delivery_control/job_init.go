package delivery_control

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"example.com/agent_delivery_kit/coordctl/internal/delivery_stage"
)

// InitJob creates the initial graph without activating it or replacing an existing graph.
func InitJob(deliveryPath string, data []byte) (string, error) {
	normalized, err := normalizeJobJSON(data)
	if err != nil {
		return "", err
	}
	var project Project
	if err := json.Unmarshal(normalized, &project); err != nil {
		return "", err
	}
	path, err := canonicalDeliveryPath(deliveryPath)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(filepath.Dir(path), "control")
	job := filepath.Join(dir, "job.json")
	err = withLock(path, func() error {
		var record deliveryRecord
		if err := readJSONFile(path, &record); err != nil {
			return err
		}
		if record.Control.State == "archived" {
			return fmt.Errorf("delivery_stage: task control is archived")
		}
		if !delivery_stage.AllowsJobInit(record.Status) {
			return fmt.Errorf("delivery_stage: job-init requires preparing_control, got %q", record.Status)
		}
		if err := checkJobDestination(path, dir, job, record); err != nil {
			return err
		}
		if err := record.checkControlGraph(&project); err != nil {
			return err
		}
		for _, task := range project.Tasks {
			if task.Status != "pending" || task.Owner != "" || task.Result != nil || task.Resolution != "" {
				return fmt.Errorf("initial task %q must be pending without owner, result, or resolution", task.ID)
			}
		}
		return withLock(job, func() error {
			info, err := os.Lstat(job)
			if errors.Is(err, os.ErrNotExist) {
				return writeAtomic(job, normalized)
			}
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("job destination %s is not a regular file", job)
			}
			existing, err := os.ReadFile(job)
			if err != nil {
				return err
			}
			saved, err := normalizeJobJSON(existing)
			if err != nil || !bytes.Equal(normalized, saved) {
				return fmt.Errorf("job %s already exists with different content", job)
			}
			return nil
		})
	})
	return job, err
}

// checkJobDestination requires the initial graph to live in the canonical control directory.
func checkJobDestination(delivery, dir, job string, record deliveryRecord) error {
	if registered := record.Control.Job; registered != "" && relativeTo(filepath.Dir(delivery), registered) != job {
		return fmt.Errorf("delivery already registers a different control path; use the existing task graph")
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("control directory %s must be a directory, not an alias", dir)
	}
	return nil
}

func normalizeJobJSON(data []byte) ([]byte, error) {
	if !json.Valid(data) {
		return nil, fmt.Errorf("task graph must be valid JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var fields map[string]any
	if err := decoder.Decode(&fields); err != nil || fields == nil {
		return nil, fmt.Errorf("task graph must be a JSON object")
	}
	normalized, err := json.MarshalIndent(fields, "", "  ")
	return append(normalized, '\n'), err
}

func (r deliveryRecord) checkControlGraph(project *Project) error {
	if err := r.checkFormat(); err != nil {
		return err
	}
	if r.Name == "" {
		return fmt.Errorf("delivery is missing name")
	}
	if len(project.Tasks) == 0 {
		return fmt.Errorf("task graph must contain a non-empty task list")
	}
	if issues := checkGraph(r.Name, project); len(issues) != 0 {
		return fmt.Errorf("%s: %s", issues[0].Code, issues[0].Message)
	}
	for _, task := range project.Tasks {
		if err := r.checkRegisteredWorktree(task); err != nil {
			return err
		}
	}
	return nil
}

// checkControlGraphEntry validates the graph while the delivery lock is held.
func (record deliveryRecord) checkControlGraphEntry(path string) error {
	projectPath, _ := locateProject(path, "", record)
	project, err := loadDeliveryGraph(projectPath)
	if err != nil {
		return fmt.Errorf("control_ready: %w", err)
	}
	if err := record.checkControlGraph(project); err != nil {
		return fmt.Errorf("control_ready: %w", err)
	}
	return nil
}
