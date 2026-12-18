package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// withDesignGate supplies independent coverage evidence for fixtures without external design prerequisites.
func withDesignGate(t *testing.T, dir, input string) string {
	t.Helper()
	var record map[string]any
	if err := json.Unmarshal([]byte(input), &record); err != nil {
		t.Fatal(err)
	}
	hash := func(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }
	writeStatusInput(t, filepath.Join(dir, "design.md"), "Fixture design without external prerequisites.")
	writeStatusInput(t, filepath.Join(dir, "design-review.md"), "Independent review confirms no prerequisite checks are needed.")
	checks := map[string]any{"version": "v1", "author": "designer",
		"document_sha256": hash("Fixture design without external prerequisites."), "items": []any{}}
	data, err := json.Marshal(checks)
	if err != nil {
		t.Fatal(err)
	}
	checks["review"] = map[string]any{"reviewer": "reviewer", "at": "2026-12-17T16:00:00+08:00",
		"result": "passed", "checks_sha256": hash(string(data)),
		"evidence": map[string]string{"path": "design-review.md", "sha256": hash("Independent review confirms no prerequisite checks are needed.")}}
	record["documents"] = map[string]any{"design": map[string]string{"path": "design.md", "version": "v1", "review_status": "confirmed", "confirmed_version": "v1"}}
	record["design_checks"] = checks
	data, err = json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDesignGateCLIRejectsAdvancementWithoutEvidence(t *testing.T) {
	dir := t.TempDir()
	delivery, patch := filepath.Join(dir, "delivery.json"), filepath.Join(dir, "patch.json")
	initial := `{"status":"designing","documents":{"design":{"version":"v1","review_status":"revising"}}}`
	writeStatusInput(t, delivery, initial)
	writeStatusInput(t, patch, `{"status":"awaiting_design_review"}`)
	var out, stderr bytes.Buffer
	code := run([]string{"delivery-update", "--delivery", delivery, "--patch", patch,
		"--expected-sha256", fmt.Sprintf("%x", sha256.Sum256([]byte(initial)))}, &out, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "design_checks") || readCoordinationFile(t, delivery) != initial {
		t.Fatalf("gate exit %d: %s", code, &stderr)
	}
}

func TestTaskCommandsShareDeferredBlockerSemantics(t *testing.T) {
	for _, operation := range []string{"claim", "complete", "skip"} {
		for _, name := range []string{"explicit deferral", "revoked", "wrong version", "ordinary blocker"} {
			t.Run(operation+"/"+name, func(t *testing.T) {
				dir := t.TempDir()
				repo, commit := gateRepository(t, dir)
				project, delivery := filepath.Join(dir, "project.json"), filepath.Join(dir, "delivery.json")
				state := "pending"
				if operation == "complete" {
					state = "claimed"
				}
				initial := fmt.Sprintf(`{"version":1,"name":"demo","tasks":[{"id":"task","repo":%q,"status":%q,"owner":"writer"}]}`, repo, state)
				writeStatusInput(t, project, initial)
				var record map[string]any
				input := withDesignGate(t, dir, `{"name":"demo","status":"developing","control":{"project":"project.json"}}`)
				if err := json.Unmarshal([]byte(input), &record); err != nil {
					t.Fatal(err)
				}
				checks := record["design_checks"].(map[string]any)
				delete(checks, "review")
				checks["items"] = []any{map[string]any{"id": "contract", "question": "Contract?",
					"impact": "Selected call.", "status": "deferred", "approval_id": "A1"}}
				approval := map[string]any{"id": "A1", "stage": "design", "version": "v1", "reviewer": "user",
					"at": "2026-12-17T16:00:00+08:00", "evidence": "Explicit deferral.", "design_check_ids": []string{"contract"}}
				record["approvals"] = []any{approval}
				stage := "design"
				switch name {
				case "revoked":
					approval["status"] = "revoked"
				case "wrong version":
					approval["version"] = "v0"
				case "ordinary blocker":
					stage = "implementation"
				}
				record["blockers"] = []any{map[string]any{"id": "contract", "stage": stage, "reason": "Needs verification.",
					"task_ids": []string{"task"}}}
				data, _ := json.Marshal(checks)
				hash := func(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
				checks["review"] = map[string]any{"reviewer": "reviewer", "at": "2026-12-17T16:00:00+08:00",
					"result": "passed", "checks_sha256": hash(data),
					"evidence": map[string]string{"path": "design-review.md", "sha256": hash([]byte("Independent review confirms no prerequisite checks are needed."))}}
				data, _ = json.Marshal(record)
				writeStatusInput(t, delivery, string(data))
				status := readStatusOutput(t, "--delivery", delivery)
				allowed := name == "explicit deferral"
				if (len(status.Ready) == 1) != (allowed && state == "pending") {
					t.Fatalf("unexpected ready tasks: %+v", status.Ready)
				}
				args := []string{operation, "--project", project, "--delivery", delivery, "--task", "task"}
				switch operation {
				case "claim":
					args = append(args, "--owner", "writer")
				case "complete":
					args = append(args, "--owner", "writer", "--commit", commit, "--validation", "passed", "--handoff", "contract")
				case "skip":
					args = append(args, "--reason", "conditional task")
				}
				var out, stderr bytes.Buffer
				code := run(args, &out, &stderr)
				if (code == 0) != allowed {
					t.Fatalf("task write disagrees with blocker status: exit %d, %s", code, &stderr)
				}
				if !allowed && readCoordinationFile(t, project) != initial {
					t.Fatal("rejected write changed the task graph")
				}
			})
		}
	}
}
