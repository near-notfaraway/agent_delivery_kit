package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskAddPreservesActiveGraph(t *testing.T) {
	dir := t.TempDir()
	repo, _ := gateRepository(t, dir)
	project := filepath.Join(dir, "project.json")
	delivery := filepath.Join(dir, "delivery.json")
	decisions := filepath.Join(dir, "decisions.jsonl")
	taskFile := filepath.Join(dir, "task.json")
	oldTask := fmt.Sprintf(`{"id":"existing","repo":%q,"status":"claimed","owner":"writer","depends_on":[],"extension":true}`, repo)
	writeStatusInput(t, project, `{"version":1,"name":"demo","tasks":[`+oldTask+`]}`)
	record := fmt.Sprintf(`{"name":"demo","status":"developing","control":{"project":"project.json"},"repositories":[{"worktree":%q}]}`, repo)
	writeStatusInput(t, delivery, record)
	const decision = "{\"id\":\"D1\",\"task_id\":\"existing\",\"needs_approval\":true}\n"
	writeStatusInput(t, decisions, decision)
	args := []string{"task-add", "--project", project, "--delivery", delivery, "--task-file", taskFile}
	spec := func(id, worktree, dependency, state string) string {
		return fmt.Sprintf(`{"id":%q,"repo":%q,"status":%q,"depends_on":[%q]}`, id, worktree, state, dependency)
	}
	assertRejected := func(input, message string) {
		t.Helper()
		before := readCoordinationFile(t, project)
		writeStatusInput(t, taskFile, input)
		var out, err bytes.Buffer
		if code := run(args, &out, &err); code != 1 || !strings.Contains(err.String(), message) {
			t.Fatalf("exit %d, stderr %q; want rejection containing %q", code, err.String(), message)
		}
		if readCoordinationFile(t, project) != before {
			t.Fatal("rejection rewrote project")
		}
	}
	assertRejected(spec("new", dir, "existing", "pending"), "registered worktree")
	assertRejected(spec("new", repo, "missing", "pending"), "unknown_dependency")
	assertRejected(spec("new", repo, "new", "pending"), "dependency_cycle")
	assertRejected(spec("new", repo, "existing", "claimed"), "pending")

	valid := spec("new", repo, "existing", "pending")
	writeStatusInput(t, taskFile, valid)
	var out, err bytes.Buffer
	if code := run(args, &out, &err); code != 0 {
		t.Fatalf("exit %d: %s", code, &err)
	}
	var graph struct{ Tasks []json.RawMessage }
	if err := json.Unmarshal([]byte(readCoordinationFile(t, project)), &graph); err != nil {
		t.Fatal(err)
	}
	if len(graph.Tasks) != 2 {
		t.Fatalf("tasks = %d; want 2", len(graph.Tasks))
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, graph.Tasks[0]); err != nil || compact.String() != oldTask {
		t.Fatalf("existing task changed: %s (%v)", &compact, err)
	}
	assertRejected(valid, "duplicate_task_id")
	if readCoordinationFile(t, delivery) != record || readCoordinationFile(t, decisions) != decision {
		t.Fatal("delivery or decision log was rewritten")
	}
}
