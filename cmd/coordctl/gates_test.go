package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestTaskCommandsEnforceDeliveryConditions exercises writes without a prior status query.
func TestTaskCommandsEnforceDeliveryConditions(t *testing.T) {
	for _, operation := range []string{"claim", "complete", "skip"} {
		t.Run(operation, func(t *testing.T) {
			dir := t.TempDir()
			repo, commit := gateRepository(t, dir)
			project := filepath.Join(dir, "project.json")
			delivery := filepath.Join(dir, "delivery.json")
			state := "pending"
			if operation == "complete" {
				state = "claimed"
			}
			initial := fmt.Sprintf(`{"version":1,"name":"demo","tasks":[
				{"id":"task","repo":%q,"status":%q,"owner":"writer"},
				{"id":"independent","repo":%q,"status":"pending"}]}`, repo, state, dir)
			writeStatusInput(t, project, initial)
			writeStatusInput(t, delivery, withDesignGate(t, dir, `{"schema_version":1,"name":"demo","status":"developing","control":{"project":"project.json"}}`))
			writeStatusInput(t, filepath.Join(dir, "decisions.jsonl"), "{\"id\":\"D1\",\"task_id\":\"task\",\"needs_approval\":true}\n")
			args := []string{operation, "--project", project, "--task", "task"}
			switch operation {
			case "claim":
				args = append(args, "--owner", "writer")
			case "complete":
				args = append(args, "--owner", "writer", "--commit", commit, "--validation", "passed", "--handoff", "contract")
			case "skip":
				args = append(args, "--reason", "existing contract")
			}
			var out, stderr bytes.Buffer
			if code := run(args, &out, &stderr); code != 2 {
				t.Errorf("missing delivery exit = %d, want 2: %s", code, &stderr)
			}
			writeStatusInput(t, project, initial)
			args = append(args, "--delivery", delivery)
			stderr.Reset()
			if code := run(args, &out, &stderr); code != 1 || !strings.Contains(stderr.String(), "D1") {
				t.Errorf("pending decision exit = %d, want D1 rejection: %s", code, &stderr)
			}
			if got := readCoordinationFile(t, project); got != initial {
				t.Fatal("rejected operation changed project")
			}
			if operation == "claim" {
				stderr.Reset()
				if code := run([]string{"claim", "--project", project, "--delivery", delivery, "--task", "independent", "--owner", "other"}, &out, &stderr); code != 0 {
					t.Fatalf("independent task blocked: %s", &stderr)
				}
			}
			writeStatusInput(t, delivery, withDesignGate(t, dir, `{"schema_version":1,"name":"demo","status":"developing","control":{"project":"project.json"},
				"approvals":[{"id":"A1","decision_id":"D1","reviewer":"user","at":"today","evidence":"review.md"}]}`))
			stderr.Reset()
			if code := run(args, &out, &stderr); code != 0 {
				t.Fatalf("approved operation exit = %d: %s", code, &stderr)
			}
		})
	}
}

// TestClaimChecksCurrentUpstreamRevision preserves the documented historical fallback.
func TestClaimChecksCurrentUpstreamRevision(t *testing.T) {
	dir := t.TempDir()
	repo, commit := gateRepository(t, dir)
	project := filepath.Join(dir, "project.json")
	delivery := filepath.Join(dir, "delivery.json")
	initial := fmt.Sprintf(`{"version":1,"name":"demo","tasks":[
		{"id":"upstream","repo":%q,"status":"completed","result":{"commit":%q,"validation":["passed"],"handoff":"contract"}},
		{"id":"downstream","repo":%q,"status":"pending","depends_on":["upstream"]}]}`, repo, commit, dir)
	for _, tc := range []struct {
		name, extra string
		allowed     bool
	}{
		{"historical fallback", "", true},
		{"invalid pointer", fmt.Sprintf(`,"repositories":[{"worktree":%q,"delivery_commit":%q}]`, repo, strings.Repeat("1", 40)), false},
		{"repair in progress", `,"corrections":[{"id":"C1","task_id":"upstream","status":"awaiting_review"}]`, false},
		{"upstream decision", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeStatusInput(t, project, initial)
			writeStatusInput(t, delivery, withDesignGate(t, dir, `{"name":"demo","status":"developing","control":{"project":"project.json"}`+tc.extra+`}`))
			log := ""
			if tc.name == "upstream decision" {
				log = "{\"id\":\"D1\",\"task_id\":\"upstream\",\"needs_approval\":true}\n"
			}
			writeStatusInput(t, filepath.Join(dir, "decisions.jsonl"), log)
			var out, stderr bytes.Buffer
			code := run([]string{"claim", "--project", project, "--delivery", delivery, "--task", "downstream", "--owner", "writer"}, &out, &stderr)
			want := 1
			if tc.allowed {
				want = 0
			}
			if code != want {
				t.Fatalf("claim exit = %d, allowed = %t: %s", code, tc.allowed, &stderr)
			}
			if !tc.allowed && readCoordinationFile(t, project) != initial {
				t.Fatal("rejected claim changed project")
			}
		})
	}
}

// TestCompleteRejectsInvalidCommit checks actual local Git objects rather than labels.
func TestCompleteRejectsInvalidCommit(t *testing.T) {
	dir := t.TempDir()
	repo, commit := gateRepository(t, dir)
	project := filepath.Join(dir, "project.json")
	delivery := filepath.Join(dir, "delivery.json")
	initial := fmt.Sprintf(`{"version":1,"name":"demo","tasks":[{"id":"task","repo":%q,"status":"claimed","owner":"writer"},
		{"id":"downstream","repo":%q,"status":"pending","depends_on":["task"]}]}`, repo, dir)
	writeStatusInput(t, delivery, withDesignGate(t, dir, `{"name":"demo","status":"developing","control":{"project":"project.json"}}`))
	for _, revision := range []string{"abc123", strings.Repeat("1", 40), commit} {
		writeStatusInput(t, project, initial)
		var out, stderr bytes.Buffer
		code := run([]string{"complete", "--project", project, "--delivery", delivery, "--task", "task", "--owner", "writer",
			"--commit", revision, "--validation", "passed", "--handoff", "contract"}, &out, &stderr)
		want := 1
		if revision == commit {
			want = 0
		}
		if code != want {
			t.Errorf("complete %s exit = %d: %s", revision, code, &stderr)
		}
		if revision != commit && readCoordinationFile(t, project) != initial {
			t.Fatal("invalid revision changed project")
		}
	}
}

// TestTaskCommandRejectsUnrelatedDelivery prevents selecting another approval record.
func TestTaskCommandRejectsUnrelatedDelivery(t *testing.T) {
	dir := t.TempDir()
	repo, _ := gateRepository(t, dir)
	project := filepath.Join(dir, "project.json")
	other := filepath.Join(dir, "other.json")
	initial := fmt.Sprintf(`{"version":1,"name":"demo","tasks":[{"id":"task","repo":%q,"status":"pending"}]}`, repo)
	writeStatusInput(t, project, initial)
	writeStatusInput(t, other, initial)
	delivery := filepath.Join(dir, "delivery.json")
	writeStatusInput(t, delivery, `{"name":"demo","status":"developing","control":{"project":"other.json"}}`)
	var out, stderr bytes.Buffer
	if code := run([]string{"claim", "--project", project, "--delivery", delivery, "--task", "task", "--owner", "writer"}, &out, &stderr); code != 1 {
		t.Fatalf("unrelated delivery exit = %d: %s", code, &stderr)
	}
	if readCoordinationFile(t, project) != initial {
		t.Fatal("unrelated delivery changed project")
	}
}

// TestDecisionThroughProjectAliasUsesTheRegisteredLog checks the same graph under two paths.
func TestDecisionThroughProjectAliasUsesTheRegisteredLog(t *testing.T) {
	dir := t.TempDir()
	repo, _ := gateRepository(t, dir)
	project := filepath.Join(dir, "project.json")
	initial := fmt.Sprintf(`{"version":1,"name":"demo","tasks":[{"id":"task","repo":%q,"status":"pending"}]}`, repo)
	writeStatusInput(t, project, initial)
	delivery := writeGateDelivery(t, project)
	alias := filepath.Join(t.TempDir(), "graph.json")
	if err := os.Symlink(project, alias); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := run([]string{"decide", "--project", alias, "--id", "D1", "--task", "task", "--original", "old",
		"--problem", "change", "--choice", "new", "--needs-approval"}, &out, &stderr); code != 0 {
		t.Fatalf("record decision through alias: %s", &stderr)
	}
	stderr.Reset()
	if code := run([]string{"claim", "--project", project, "--delivery", delivery, "--task", "task", "--owner", "writer"}, &out, &stderr); code != 1 {
		t.Fatalf("alias decision bypassed gate: exit = %d: %s", code, &stderr)
	}
	if readCoordinationFile(t, project) != initial {
		t.Fatal("alias decision bypass changed task")
	}
}

// gateRepository creates a local commit without invoking user commit hooks.
func gateRepository(t *testing.T, dir string) (string, string) {
	t.Helper()
	repo := filepath.Join(dir, "repo")
	git := func(input string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("", "init", "-q", repo)
	tree := git("", "-C", repo, "hash-object", "-w", "-t", "tree", "--stdin")
	commit := git("tree "+tree+"\nauthor Fixture <fixture@example.test> 1700000000 +0000\ncommitter Fixture <fixture@example.test> 1700000000 +0000\n\nfixture\n",
		"-C", repo, "hash-object", "-w", "-t", "commit", "--stdin")
	return repo, commit
}

// writeGateDelivery registers the fixture's actual graph for task operations.
func writeGateDelivery(t *testing.T, project string) string {
	t.Helper()
	delivery := filepath.Join(filepath.Dir(project), "delivery.json")
	data, err := json.Marshal(map[string]any{"name": "demo", "status": "developing", "control": map[string]string{"project": project}})
	if err != nil {
		t.Fatal(err)
	}
	writeStatusInput(t, delivery, withDesignGate(t, filepath.Dir(project), string(data)))
	return delivery
}
