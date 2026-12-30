package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Task command flags and output.

func TestStatusUsesOnlyCanonicalTaskGraphLocation(t *testing.T) {
	dir := t.TempDir()
	control := filepath.Join(dir, "control")
	if err := os.Mkdir(control, 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(control, "project.json")
	writeFixtureFile(t, old, `{"name":"demo","version":1,"tasks":[]}`)
	path := filepath.Join(dir, "delivery.json")
	writeFixtureFile(t, path, `{"schema_version":2,"name":"demo","status":"developing","control":{"project":"control/project.json","directory":"control"}}`)
	var out, stderr bytes.Buffer
	if code := run([]string{"status", "--delivery", path}, &out, &stderr); code != 0 {
		t.Fatalf("status: %d: %s", code, &stderr)
	}
	var status map[string]json.RawMessage
	if err := json.Unmarshal(out.Bytes(), &status); err != nil || status["project"] != nil ||
		!strings.Contains(string(status["job"]), "/control/job.json") ||
		!strings.Contains(string(status["graph_issues"]), "missing_project") {
		t.Fatalf("status used a retired task graph location or output field: %s (%v)", &out, err)
	}
	stderr.Reset()
	if code := run([]string{"summary", "--project", old}, &out, &stderr); code != 2 || !strings.Contains(stderr.String(), "flag provided but not defined") {
		t.Fatalf("obsolete --project accepted: %d %s", code, &stderr)
	}
}

func TestRunClaimAndSummary(t *testing.T) {
	dir := t.TempDir()
	projectPath := filepath.Join(dir, "project.json")
	initial := `{
  "version": 1,
  "name": "demo",
  "tasks": [
    {"id": "T1", "repo": "api", "status": "pending", "depends_on": []},
    {"id": "T2", "repo": "service", "status": "pending", "depends_on": ["T1"]}
  ]
}`
	if err := os.WriteFile(projectPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"claim", "--job", projectPath, "--delivery", writeTaskDeliveryFixture(t, projectPath), "--task", "T1", "--owner", "api-agent"}, &stdout, &stderr); code != 0 {
		t.Fatalf("claim exit = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "claimed T1") {
		t.Fatalf("claim stdout = %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"summary", "--job", projectPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("summary exit = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"claimed": 1`) || !strings.Contains(stdout.String(), `"pending": 1`) {
		t.Fatalf("summary stdout = %q", stdout.String())
	}
}

func TestRunCompleteRequiresEvidenceFlags(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"complete", "--job", "job.json", "--task", "T1", "--owner", "agent"}, &stdout, &stderr)
	if code == 0 {
		t.Fatalf("complete exit = 0, want failure")
	}
	if !strings.Contains(stderr.String(), "commit, validation, and handoff are required") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestRunContextPrintsUpstreamHandoff(t *testing.T) {
	dir := t.TempDir()
	projectPath := filepath.Join(dir, "project.json")
	initial := `{
  "version": 1,
  "name": "demo",
  "tasks": [
    {"id": "T1", "repo": "api", "status": "completed", "depends_on": [], "result": {"commit": "v1", "validation": ["passed"], "handoff": "Item schema v1"}},
    {"id": "T2", "repo": "sdk", "status": "pending", "depends_on": ["T1"]}
  ]
}`
	if err := os.WriteFile(projectPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"context", "--job", projectPath, "--task", "T2"}, &stdout, &stderr); code != 0 {
		t.Fatalf("context exit = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Item schema v1") {
		t.Fatalf("context stdout = %q", stdout.String())
	}
}

func TestRunSkipAndDecision(t *testing.T) {
	dir := t.TempDir()
	projectPath := filepath.Join(dir, "project.json")
	initial := `{"version":1,"name":"demo","tasks":[{"id":"T1","repo":"sdk","status":"pending","depends_on":[]}]}`
	if err := os.WriteFile(projectPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"skip", "--job", projectPath, "--delivery", writeTaskDeliveryFixture(t, projectPath), "--task", "T1", "--reason", "not required by v1"}, &stdout, &stderr); code != 0 {
		t.Fatalf("skip exit = %d, stderr = %q", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	args := []string{"decide", "--job", projectPath, "--delivery", filepath.Join(dir, "delivery.json"), "--id", "D1", "--task", "T1", "--original", "generate SDK", "--problem", "no public client", "--choice", "skip SDK", "--needs-approval"}
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("decide exit = %d, stderr = %q", code, stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, "decisions.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"needs_approval":true`) || !strings.Contains(string(data), `"choice":"skip SDK"`) {
		t.Fatalf("decision log = %s", data)
	}
}

// Task command gates and agreement with status.

// TestTaskCommandsEnforceDeliveryConditions exercises writes without a prior status query.
func TestTaskCommandsEnforceDeliveryConditions(t *testing.T) {
	for _, operation := range []string{"claim", "complete", "skip"} {
		t.Run(operation, func(t *testing.T) {
			dir := t.TempDir()
			repo, commit := newFixtureRepository(t, dir)
			project := filepath.Join(dir, "project.json")
			delivery := filepath.Join(dir, "delivery.json")
			state := "pending"
			if operation == "complete" {
				state = "claimed"
			}
			initial := fmt.Sprintf(`{"version":1,"name":"demo","tasks":[
				{"id":"task","repo":%q,"status":%q,"owner":"writer"},
				{"id":"independent","repo":%q,"status":"pending"}]}`, repo, state, dir)
			writeFixtureFile(t, project, initial)
			writeFixtureFile(t, delivery, withDesignGate(t, dir, `{"name":"demo","status":"developing","control":{"job":"project.json"}}`))
			writeFixtureFile(t, filepath.Join(dir, "decisions.jsonl"), "{\"id\":\"D1\",\"task_id\":\"task\",\"needs_approval\":true}\n")
			args := []string{operation, "--job", project, "--task", "task"}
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
			writeFixtureFile(t, project, initial)
			args = append(args, "--delivery", delivery)
			stderr.Reset()
			if code := run(args, &out, &stderr); code != 1 || !strings.Contains(stderr.String(), "D1") {
				t.Errorf("pending decision exit = %d, want D1 rejection: %s", code, &stderr)
			}
			if got := readFixtureFile(t, project); got != initial {
				t.Fatal("rejected operation changed project")
			}
			if operation == "claim" {
				stderr.Reset()
				if code := run([]string{"claim", "--job", project, "--delivery", delivery, "--task", "independent", "--owner", "other"}, &out, &stderr); code != 0 {
					t.Fatalf("independent task blocked: %s", &stderr)
				}
			}
			writeFixtureFile(t, delivery, withDesignGate(t, dir, fmt.Sprintf(`{"name":"demo","status":"developing","control":{"job":"project.json"},
				"repositories":[{"alias":"api","worktree":%q,"branch":"delivery","base_commit":%q}],
				"approvals":[{"id":"A1","decision_id":"D1","reviewer":"user","at":"today","evidence":"review.md"}]}`, repo, commit)))
			stderr.Reset()
			if code := run(args, &out, &stderr); code != 0 {
				t.Fatalf("approved operation exit = %d: %s", code, &stderr)
			}
		})
	}
}

func TestCompleteWaitsForUpstreamRepair(t *testing.T) {
	dir := t.TempDir()
	repo, commit := newFixtureRepository(t, dir)
	project := filepath.Join(dir, "job.json")
	delivery := writeTaskDeliveryFixture(t, project, fixtureRepoRecord(repo, commit))
	initial := fmt.Sprintf(`{"version":1,"name":"demo","tasks":[{"id":"up","repo":%q,"status":"completed","result":{"commit":%q}},{"id":"down","repo":%q,"status":"claimed","owner":"writer","depends_on":["up"]}]}`, repo, commit, repo)
	writeFixtureFile(t, project, initial)
	var record map[string]any
	if err := json.Unmarshal([]byte(readFixtureFile(t, delivery)), &record); err != nil {
		t.Fatal(err)
	}
	record["corrections"] = []any{map[string]string{"id": "C1", "task_id": "up", "status": "awaiting_review"}}
	data, _ := json.Marshal(record)
	writeFixtureFile(t, delivery, string(data))
	var out, stderr bytes.Buffer
	code := run([]string{"complete", "--job", project, "--delivery", delivery, "--task", "down", "--owner", "writer", "--commit", commit, "--validation", "passed", "--handoff", "ready"}, &out, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "dependency_revision_unavailable") || readFixtureFile(t, project) != initial {
		t.Fatalf("unresolved upstream: exit %d: %s", code, &stderr)
	}
}

// TestClaimChecksCurrentUpstreamRevision preserves the documented historical fallback.
func TestClaimChecksCurrentUpstreamRevision(t *testing.T) {
	dir := t.TempDir()
	repo, commit := newFixtureRepository(t, dir)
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
			writeFixtureFile(t, project, initial)
			writeFixtureFile(t, delivery, withDesignGate(t, dir, `{"name":"demo","status":"developing","control":{"job":"project.json"}`+tc.extra+`}`))
			log := ""
			if tc.name == "upstream decision" {
				log = "{\"id\":\"D1\",\"task_id\":\"upstream\",\"needs_approval\":true}\n"
			}
			writeFixtureFile(t, filepath.Join(dir, "decisions.jsonl"), log)
			var out, stderr bytes.Buffer
			code := run([]string{"claim", "--job", project, "--delivery", delivery, "--task", "downstream", "--owner", "writer"}, &out, &stderr)
			want := 1
			if tc.allowed {
				want = 0
			}
			if code != want {
				t.Fatalf("claim exit = %d, allowed = %t: %s", code, tc.allowed, &stderr)
			}
			if !tc.allowed && readFixtureFile(t, project) != initial {
				t.Fatal("rejected claim changed project")
			}
		})
	}
}

// TestCompleteRejectsInvalidCommit checks actual local Git objects rather than labels.
func TestCompleteRejectsInvalidCommit(t *testing.T) {
	dir := t.TempDir()
	repo, commit := newFixtureRepository(t, dir)
	project := filepath.Join(dir, "project.json")
	delivery := writeTaskDeliveryFixture(t, project, fixtureRepoRecord(repo, commit))
	initial := fmt.Sprintf(`{"version":1,"name":"demo","tasks":[{"id":"task","repo":%q,"status":"claimed","owner":"writer"},
		{"id":"downstream","repo":%q,"status":"pending","depends_on":["task"]}]}`, repo, dir)
	for _, revision := range []string{"abc123", strings.Repeat("1", 40), commit} {
		writeFixtureFile(t, project, initial)
		var out, stderr bytes.Buffer
		code := run([]string{"complete", "--job", project, "--delivery", delivery, "--task", "task", "--owner", "writer",
			"--commit", revision, "--validation", "passed", "--handoff", "contract"}, &out, &stderr)
		want := 1
		if revision == commit {
			want = 0
		}
		if code != want {
			t.Errorf("complete %s exit = %d: %s", revision, code, &stderr)
		}
		if revision != commit && readFixtureFile(t, project) != initial {
			t.Fatal("invalid revision changed project")
		}
	}
}

// TestTaskCommandRejectsUnrelatedDelivery prevents selecting another approval record.
func TestTaskCommandRejectsUnrelatedDelivery(t *testing.T) {
	dir := t.TempDir()
	repo, _ := newFixtureRepository(t, dir)
	project := filepath.Join(dir, "project.json")
	other := filepath.Join(dir, "other.json")
	initial := fmt.Sprintf(`{"version":1,"name":"demo","tasks":[{"id":"task","repo":%q,"status":"pending"}]}`, repo)
	writeFixtureFile(t, project, initial)
	writeFixtureFile(t, other, initial)
	delivery := filepath.Join(dir, "delivery.json")
	writeFixtureFile(t, delivery, `{"schema_version":2,"name":"demo","status":"developing","control":{"job":"other.json"}}`)
	var out, stderr bytes.Buffer
	if code := run([]string{"claim", "--job", project, "--delivery", delivery, "--task", "task", "--owner", "writer"}, &out, &stderr); code != 1 {
		t.Fatalf("unrelated delivery exit = %d: %s", code, &stderr)
	}
	if readFixtureFile(t, project) != initial {
		t.Fatal("unrelated delivery changed project")
	}
}

// TestDecisionThroughProjectAliasUsesTheRegisteredLog checks the same graph under two paths.
func TestDecisionThroughProjectAliasUsesTheRegisteredLog(t *testing.T) {
	dir := t.TempDir()
	repo, _ := newFixtureRepository(t, dir)
	project := filepath.Join(dir, "project.json")
	initial := fmt.Sprintf(`{"version":1,"name":"demo","tasks":[{"id":"task","repo":%q,"status":"pending"}]}`, repo)
	writeFixtureFile(t, project, initial)
	delivery := writeTaskDeliveryFixture(t, project)
	alias := filepath.Join(t.TempDir(), "graph.json")
	if err := os.Symlink(project, alias); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := run([]string{"decide", "--job", alias, "--delivery", delivery, "--id", "D1", "--task", "task", "--original", "old",
		"--problem", "change", "--choice", "new", "--needs-approval"}, &out, &stderr); code != 0 {
		t.Fatalf("record decision through alias: %s", &stderr)
	}
	stderr.Reset()
	if code := run([]string{"claim", "--job", project, "--delivery", delivery, "--task", "task", "--owner", "writer"}, &out, &stderr); code != 1 {
		t.Fatalf("alias decision bypassed gate: exit = %d: %s", code, &stderr)
	}
	if readFixtureFile(t, project) != initial {
		t.Fatal("alias decision bypass changed task")
	}
}

func TestTaskCommandsShareDeferredBlockerSemantics(t *testing.T) {
	for _, operation := range []string{"claim", "complete", "skip"} {
		for _, name := range []string{"explicit deferral", "revoked", "wrong version", "ordinary blocker"} {
			t.Run(operation+"/"+name, func(t *testing.T) {
				dir := t.TempDir()
				repo, commit := newFixtureRepository(t, dir)
				project, delivery := filepath.Join(dir, "project.json"), filepath.Join(dir, "delivery.json")
				state := "pending"
				if operation == "complete" {
					state = "claimed"
				}
				initial := fmt.Sprintf(`{"version":1,"name":"demo","tasks":[{"id":"task","repo":%q,"status":%q,"owner":"writer"}]}`, repo, state)
				writeFixtureFile(t, project, initial)
				var record map[string]any
				input := withDesignGate(t, dir, `{"name":"demo","status":"developing","control":{"job":"project.json"}}`)
				if err := json.Unmarshal([]byte(input), &record); err != nil {
					t.Fatal(err)
				}
				checks := record["design_checks"].(map[string]any)
				record["repositories"] = []map[string]string{fixtureRepoRecord(repo, commit)}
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
				writeFixtureFile(t, delivery, string(data))
				status := readStatusOutput(t, "--delivery", delivery)
				allowed := name == "explicit deferral"
				if (len(status.Ready) == 1) != (allowed && state == "pending") {
					t.Fatalf("unexpected ready tasks: %+v", status.Ready)
				}
				args := []string{operation, "--job", project, "--delivery", delivery, "--task", "task"}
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
				if !allowed && readFixtureFile(t, project) != initial {
					t.Fatal("rejected write changed the task graph")
				}
			})
		}
	}
}

// Task graph initialization and updates.

func TestJobInitAndControlReady(t *testing.T) {
	dir := t.TempDir()
	repo, _ := newFixtureRepository(t, dir)
	delivery, candidate, patch := filepath.Join(dir, "delivery.json"), filepath.Join(dir, "candidate.json"), filepath.Join(dir, "patch.json")
	controlDir := filepath.Join(dir, "control")
	if err := os.Mkdir(controlDir, 0o700); err != nil {
		t.Fatal(err)
	}
	job := filepath.Join(controlDir, "job.json")
	seed := withDesignGate(t, dir, fmt.Sprintf(`{"schema_version":2,"name":"demo","status":"preparing_control","repositories":[{"worktree":%q}],"activities":[],
"created_at":"2020-01-01T00:00:00Z","updated_at":"2020-01-01T00:01:00Z","history":[
{"id":"s0","from":null,"to":"init","at":"2020-01-01T00:00:00Z"},
{"id":"s1","from":"init","to":"preparing_control","at":"2020-01-01T00:01:00Z"}]}`, repo))
	writeFixtureFile(t, delivery, seed)
	ready := []string{"delivery-update", "--delivery", delivery, "--patch", patch}
	advance := func(t *testing.T, field, graph string) []string {
		t.Helper()
		data := []byte(readFixtureFile(t, delivery))
		var record struct{ History []json.RawMessage }
		if err := json.Unmarshal(data, &record); err != nil {
			t.Fatal(err)
		}
		history, err := json.Marshal(append(record.History, json.RawMessage(`{"reason":"Activate graph","evidence":"fixture"}`)))
		if err != nil {
			t.Fatal(err)
		}
		writeFixtureFile(t, patch, fmt.Sprintf(`{"status":"control_ready","control":{%q:%q},"history":%s}`, field, graph, history))
		return append(ready, "--expected-sha256", fmt.Sprintf("%x", sha256.Sum256(data)))
	}
	init := []string{"job-init", "--delivery", delivery, "--job-file", candidate}
	check := func(t *testing.T, args []string, code int, message string) {
		t.Helper()
		var out, stderr bytes.Buffer
		if got := run(args, &out, &stderr); got != code || !strings.Contains(stderr.String(), message) {
			t.Fatalf("%s: exit=%d stdout=%q stderr=%q; want exit=%d containing %q", args[0], got, &out, &stderr, code, message)
		}
	}
	graph := func(worktree, state, dependency string) string {
		return fmt.Sprintf(`{"version":1,"name":"demo","tasks":[{"id":"T1","repo":%q,"status":%q,"depends_on":%s}],"extension":true}`, worktree, state, dependency)
	}
	valid := graph(repo, "pending", "[]")
	t.Run("rejects activation without a registered graph", func(t *testing.T) {
		check(t, advance(t, "job", "control/job.json"), 1, "job.json")
		if got := readFixtureFile(t, delivery); got != seed {
			t.Fatal("rejected activation rewrote delivery")
		}
	})
	t.Run("rejects invalid initial graphs", func(t *testing.T) {
		for _, tc := range []struct{ graph, errorText string }{
			{`{"version":1,"name":"demo","tasks":[]}`, "non-empty"},
			{graph(repo, "claimed", "[]"), "pending"},
			{graph(repo, "pending", `["T1"]`), "dependency_cycle"},
			{graph(dir, "pending", "[]"), "registered worktree"},
		} {
			writeFixtureFile(t, candidate, tc.graph)
			check(t, init, 1, tc.errorText)
			if _, err := os.Stat(job); !os.IsNotExist(err) {
				t.Fatalf("invalid input created job: %v", err)
			}
		}
	})
	t.Run("does not overwrite a different registered graph location", func(t *testing.T) {
		writeFixtureFile(t, candidate, valid)
		var record map[string]any
		if err := json.Unmarshal([]byte(seed), &record); err != nil {
			t.Fatal(err)
		}
		record["control"] = map[string]string{"job": "other/job.json"}
		data, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		writeFixtureFile(t, delivery, string(data))
		check(t, init, 1, "different control path")
		writeFixtureFile(t, delivery, seed)
	})
	t.Run("serializes competing initialization and supports retry", func(t *testing.T) {
		other := filepath.Join(dir, "other.json")
		alternate := strings.Replace(valid, `"extension":true`, `"extension":false`, 1)
		writeFixtureFile(t, candidate, valid)
		writeFixtureFile(t, other, alternate)
		type attempt struct {
			code   int
			source string
			stderr string
		}
		start, results := make(chan struct{}), make(chan attempt, 2)
		for _, source := range []string{candidate, other} {
			go func() {
				var out, stderr bytes.Buffer
				<-start
				code := run([]string{"job-init", "--delivery", delivery, "--job-file", source}, &out, &stderr)
				results <- attempt{code, source, stderr.String()}
			}()
		}
		close(start)
		firstAttempt, secondAttempt := <-results, <-results
		if secondAttempt.code == 0 {
			firstAttempt, secondAttempt = secondAttempt, firstAttempt
		}
		if firstAttempt.code != 0 || secondAttempt.code != 1 || !strings.Contains(secondAttempt.stderr, "different") {
			t.Fatalf("unexpected competing init results: %+v, %+v", firstAttempt, secondAttempt)
		}
		winner, extension := valid, `"extension": true`
		if firstAttempt.source == other {
			winner, extension = alternate, `"extension": false`
		}
		first := readFixtureFile(t, job)
		if !strings.Contains(first, extension) || readFixtureFile(t, delivery) != seed {
			t.Fatal("creation lost graph fields or rewrote delivery")
		}
		writeFixtureFile(t, candidate, " \n"+winner)
		check(t, init, 0, "")
		if readFixtureFile(t, job) != first {
			t.Fatal("retry rewrote job")
		}
	})
	t.Run("activates and claims the registered job", func(t *testing.T) {
		check(t, advance(t, "job", "control/job.json"), 0, "")
		var out, stderr bytes.Buffer
		if code := run([]string{"status", "--delivery", delivery}, &out, &stderr); code != 0 {
			t.Fatalf("status exit=%d stderr=%q", code, &stderr)
		}
		resolvedJob, err := filepath.EvalSymlinks(job)
		if err != nil {
			t.Fatal(err)
		}
		var status map[string]any
		if err := json.Unmarshal(out.Bytes(), &status); err != nil || status["job"] != resolvedJob || status["project"] != nil {
			t.Fatalf("status must expose only the registered job: %s (%v)", &out, err)
		}
		check(t, []string{"claim", "--delivery", delivery, "--job", job, "--task", "T1", "--owner", "writer"}, 0, "")
		check(t, init, 1, "preparing_control")
	})
}

func TestTaskAddPreservesActiveGraph(t *testing.T) {
	dir := t.TempDir()
	repo, _ := newFixtureRepository(t, dir)
	project := filepath.Join(dir, "project.json")
	delivery := filepath.Join(dir, "delivery.json")
	decisions := filepath.Join(dir, "decisions.jsonl")
	taskFile := filepath.Join(dir, "task.json")
	oldTask := fmt.Sprintf(`{"id":"existing","repo":%q,"status":"claimed","owner":"writer","depends_on":[],"extension":true}`, repo)
	writeFixtureFile(t, project, `{"version":1,"name":"demo","tasks":[`+oldTask+`]}`)
	record := fmt.Sprintf(`{"schema_version":2,"name":"demo","status":"developing","control":{"job":"project.json"},"repositories":[{"worktree":%q}]}`, repo)
	writeFixtureFile(t, delivery, record)
	const decision = "{\"id\":\"D1\",\"task_id\":\"existing\",\"needs_approval\":true}\n"
	writeFixtureFile(t, decisions, decision)
	args := []string{"task-add", "--job", project, "--delivery", delivery, "--task-file", taskFile}
	spec := func(id, worktree, dependency, state string) string {
		return fmt.Sprintf(`{"id":%q,"repo":%q,"status":%q,"depends_on":[%q]}`, id, worktree, state, dependency)
	}
	assertRejected := func(input, message string) {
		t.Helper()
		before := readFixtureFile(t, project)
		writeFixtureFile(t, taskFile, input)
		var out, err bytes.Buffer
		if code := run(args, &out, &err); code != 1 || !strings.Contains(err.String(), message) {
			t.Fatalf("exit %d, stderr %q; want rejection containing %q", code, err.String(), message)
		}
		if readFixtureFile(t, project) != before {
			t.Fatal("rejection rewrote project")
		}
	}
	assertRejected(spec("new", dir, "existing", "pending"), "registered worktree")
	assertRejected(spec("new", repo, "missing", "pending"), "unknown_dependency")
	assertRejected(spec("new", repo, "new", "pending"), "dependency_cycle")
	assertRejected(spec("new", repo, "existing", "claimed"), "pending")

	valid := spec("new", repo, "existing", "pending")
	writeFixtureFile(t, taskFile, valid)
	var out, err bytes.Buffer
	if code := run(args, &out, &err); code != 0 {
		t.Fatalf("exit %d: %s", code, &err)
	}
	var graph struct{ Tasks []json.RawMessage }
	if err := json.Unmarshal([]byte(readFixtureFile(t, project)), &graph); err != nil {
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
	if readFixtureFile(t, delivery) != record || readFixtureFile(t, decisions) != decision {
		t.Fatal("delivery or decision log was rewritten")
	}
}

// Delivery record updates and corrections.

// TestDeliveryUpdatePreservesFieldsAndRejectsStaleWrites exercises the complete writer workflow.
func TestDeliveryUpdatePreservesFieldsAndRejectsStaleWrites(t *testing.T) {
	dir := t.TempDir()
	delivery := filepath.Join(dir, "delivery.json")
	patch := filepath.Join(dir, "patch.json")
	initial := `{"name":"demo","status":"init","documents":{"design":{"version":"v1","extension":9007199254740993}},"history":[{"reason":"created","evidence":"fixture"}],"extension":{"enabled":true}}`
	writeFixtureFile(t, patch, initial)
	call := func(expected string, wantCode int) string {
		t.Helper()
		var out, stderr bytes.Buffer
		code := run([]string{"delivery-update", "--delivery", delivery, "--patch", patch, "--expected-sha256", expected}, &out, &stderr)
		if code != wantCode {
			t.Fatalf("delivery-update exit = %d, want %d: %s", code, wantCode, &stderr)
		}
		return stderr.String()
	}
	call("absent", 0)
	before := readFixtureFile(t, delivery)
	if info, err := os.Stat(delivery + ".lock"); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("canonical lock missing: %v (%v)", info, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".delivery.lock")); !os.IsNotExist(err) {
		t.Fatalf("legacy lock created: %v", err)
	}
	writeFixtureFile(t, patch, `{"documents":{"design":{"version":"v2"}}}`)
	call(fmt.Sprintf("%x", sha256.Sum256([]byte(before))), 0)
	after := readFixtureFile(t, delivery)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(after), &fields); err != nil {
		t.Fatal(err)
	}
	if string(bytes.TrimSpace(fields["status"])) != `"init"` ||
		!strings.Contains(string(fields["documents"]), "9007199254740993") ||
		!strings.Contains(string(fields["documents"]), `"v2"`) ||
		!strings.Contains(string(fields["history"]), "created") ||
		!strings.Contains(string(fields["extension"]), "true") {
		t.Fatalf("patch lost existing fields: %s", after)
	}
	if message := call(fmt.Sprintf("%x", sha256.Sum256([]byte(before))), 1); !strings.Contains(message, "changed") {
		t.Fatalf("missing conflict diagnostic: %s", message)
	}
	if message := call("absent", 1); !strings.Contains(message, "already exists") {
		t.Fatalf("missing creation conflict diagnostic: %s", message)
	}
	if readFixtureFile(t, delivery) != after {
		t.Fatal("rejected write changed the delivery")
	}
}

func TestDeliveryUpdateRecordsCorrectionAndPushWithoutReplacingHistory(t *testing.T) {
	delivery, commit, original := correctionFixture(t)
	project := filepath.Join(filepath.Dir(delivery), "project.json")
	writeFixtureFile(t, project, `{"version":1,"tasks":[{"result":{"commit":"original"}}]}`)
	push := filepath.Join(filepath.Dir(delivery), "push.json")
	writeFixtureFile(t, push, fmt.Sprintf(`{"repo":"api","remote":"origin","ref":"refs/heads/dev-demo",
		"commit":%q,"remote_commit":%q,"purpose":"delivery","result":"pushed","verified_at":"2026-12-11T17:00:00+08:00"}`, commit, commit))
	for i := 0; i < 2; i++ {
		if i == 1 {
			data := strings.Replace(readFixtureFile(t, push), `"origin"`, `"ori\u0067in"`, 1)
			data = strings.Replace(data, `"pushed"`, `"already_synced"`, 1)
			data = strings.Replace(data, `"purpose":"delivery"`, `"purpose":"deployment_validation"`, 1)
			writeFixtureFile(t, push, data)
		}
		if code, message := runCorrectionUpdate(t, delivery, commit, "--push-evidence", "push.json"); code != 0 {
			t.Fatalf("record correction: exit %d: %s", code, message)
		}
	}
	after := readFixtureFile(t, delivery)
	var record struct {
		Repositories []struct {
			DeliveryCommit string `json:"delivery_commit"`
		}
		Corrections []struct {
			Commit   string
			Original string `json:"original_task_commit"`
		}
		Pushes []json.RawMessage
	}
	if err := json.Unmarshal([]byte(after), &record); err != nil {
		t.Fatal(err)
	}
	if record.Repositories[0].DeliveryCommit != commit || record.Corrections[0].Commit != commit ||
		record.Corrections[0].Original != original || len(record.Pushes) != 2 ||
		!strings.Contains(string(record.Pushes[0]), "original-push") ||
		!strings.Contains(string(record.Pushes[1]), `"pushed"`) ||
		!strings.Contains(string(record.Pushes[1]), `"delivery"`) ||
		strings.Count(after, "9007199254740993") != 3 ||
		!strings.Contains(after, `"verifying"`) || !strings.Contains(after, `"original"`) {
		t.Fatalf("lost current revision, history or unknown fields: %s", after)
	}
	if readFixtureFile(t, project) != `{"version":1,"tasks":[{"result":{"commit":"original"}}]}` {
		t.Fatal("changed original task result")
	}
}

func TestDeliveryUpdateRejectsUnverifiedCorrection(t *testing.T) {
	for _, change := range []struct{ name, from, to string }{
		{"missing approval", `"approval_id":"A1"`, `"approval_id":"missing"`},
		{"empty approval identity", `"approval_id":"A1"`, `"approval_id":""`},
		{"revoked approval", `"reviewer":"user"`, `"status":"revoked","reviewer":"user"`},
		{"missing review", `"review":"review.md"`, `"review":null`},
		{"missing repository", `"repo":"api","original_task_commit"`, `"repo":"unknown","original_task_commit"`},
		{"cancelled correction", `"id":"C1"`, `"id":"C1","cancelled_at":"today"`},
		{"stale version", `"status":"verifying"`, `"status":"verifying"`},
	} {
		t.Run(change.name, func(t *testing.T) {
			delivery, commit, _ := correctionFixture(t)
			data := strings.Replace(readFixtureFile(t, delivery), change.from, change.to, 1)
			if change.name == "empty approval identity" {
				data = strings.Replace(data, `"id":"A1"`, `"id":""`, 1)
			}
			writeFixtureFile(t, delivery, data)
			var extra []string
			if change.name == "stale version" {
				extra = []string{"--expected-sha256", strings.Repeat("0", 64)}
			}
			if code, message := runCorrectionUpdate(t, delivery, commit, extra...); code != 1 {
				t.Fatalf("expected rejection, exit %d: %s", code, message)
			}
			if readFixtureFile(t, delivery) != data {
				t.Fatal("rejected correction changed the record")
			}
		})
	}
	t.Run("mismatched remote commit", func(t *testing.T) {
		delivery, commit, original := correctionFixture(t)
		before := readFixtureFile(t, delivery)
		writeFixtureFile(t, filepath.Join(filepath.Dir(delivery), "push.json"), fmt.Sprintf(
			`{"repo":"api","commit":%q,"remote_commit":%q,"result":"pushed"}`, commit, original))
		if code, message := runCorrectionUpdate(t, delivery, commit, "--push-evidence", "push.json"); code != 1 {
			t.Fatalf("expected rejection, exit %d: %s", code, message)
		}
		if readFixtureFile(t, delivery) != before {
			t.Fatal("push failure partly updated the correction")
		}
	})
}

func TestDeliveryUpdateCorrectionFlagValidation(t *testing.T) {
	for _, args := range [][]string{
		{"--correction", "C1"},
		{"--commit", strings.Repeat("a", 40)},
		{"--push-evidence", "push.json"},
		{"--patch", "patch.json", "--correction", "C1", "--commit", strings.Repeat("a", 40)},
	} {
		var out, stderr bytes.Buffer
		if code := run(append([]string{"delivery-update", "--delivery", "delivery.json", "--expected-sha256", "absent"}, args...), &out, &stderr); code != 2 {
			t.Fatalf("flags %v: exit %d: %s", args, code, &stderr)
		}
	}
}

// TestDeliveryUpdateValidatesInput ensures rejected patches leave the record intact.
func TestDeliveryUpdateValidatesInput(t *testing.T) {
	cases := []struct {
		name, initial, patch, expected, message string
	}{
		{"invalid JSON", `{"status":"init"}`, `{`, "", "patch"},
		{"non-object patch", `{"status":"init"}`, `[]`, "", "object"},
		{"null patch", `{"status":"init"}`, `null`, "", "object"},
		{"corrupt record", `{"status":`, `{}`, "", "delivery"},
		{"non-object record", `[]`, `{}`, "", "object"},
		{"null record", `null`, `{}`, "", "object"},
		{"invalid digest", `{"status":"init"}`, `{}`, "bad", "SHA-256"},
		{"wrong digest", `{"status":"init"}`, `{}`, strings.Repeat("0", 64), "changed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			delivery, patch := filepath.Join(dir, "delivery.json"), filepath.Join(dir, "patch.json")
			writeFixtureFile(t, delivery, tc.initial)
			writeFixtureFile(t, patch, tc.patch)
			expected := tc.expected
			if expected == "" {
				expected = fmt.Sprintf("%x", sha256.Sum256([]byte(tc.initial)))
			}
			var out, stderr bytes.Buffer
			code := run([]string{"delivery-update", "--delivery", delivery, "--patch", patch, "--expected-sha256", expected}, &out, &stderr)
			if code != 1 || !strings.Contains(stderr.String(), tc.message) {
				t.Fatalf("exit = %d, stderr = %q", code, &stderr)
			}
			if readFixtureFile(t, delivery) != tc.initial {
				t.Fatal("rejected patch changed the delivery")
			}
		})
	}
	t.Run("required flags", func(t *testing.T) {
		var out, stderr bytes.Buffer
		if code := run([]string{"delivery-update", "--delivery", "delivery.json"}, &out, &stderr); code != 2 {
			t.Fatalf("missing flags exit = %d: %s", code, &stderr)
		}
	})
}

// TestDeliveryUpdateMergePatch checks object recursion, null deletion and array replacement.
func TestDeliveryUpdateMergePatch(t *testing.T) {
	dir := t.TempDir()
	delivery, patch := filepath.Join(dir, "delivery.json"), filepath.Join(dir, "patch.json")
	initial := `{"schema_version":2,"status":"init","remove":1,"nested":{"keep":true,"remove":1},"ext_list":[{"id":"old"}],"scalar":1}`
	writeFixtureFile(t, delivery, initial)
	writeFixtureFile(t, patch, `{"remove":null,"nested":{"remove":null,"new":2},"ext_list":[{"id":"old"},{"id":"new"}],"scalar":{"added":true}}`)
	var out, stderr bytes.Buffer
	args := []string{"delivery-update", "--delivery", delivery, "--patch", patch, "--expected-sha256", fmt.Sprintf("%x", sha256.Sum256([]byte(initial)))}
	if code := run(args, &out, &stderr); code != 0 {
		t.Fatalf("exit = %d: %s", code, &stderr)
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(readFixtureFile(t, delivery)), &record); err != nil {
		t.Fatal(err)
	}
	if _, exists := record["remove"]; exists {
		t.Fatal("null did not remove the field")
	}
	nested, ok := record["nested"].(map[string]any)
	if !ok || len(nested) != 2 || nested["keep"] != true || nested["new"] != float64(2) {
		t.Fatalf("nested object = %#v", record["nested"])
	}
	extList, ok := record["ext_list"].([]any)
	if !ok || len(extList) != 2 {
		t.Fatalf("ext_list = %#v", record["ext_list"])
	}
	scalar, ok := record["scalar"].(map[string]any)
	if !ok || scalar["added"] != true {
		t.Fatalf("scalar = %#v", record["scalar"])
	}
}

func TestDesignGateCLIRejectsAdvancementWithoutEvidence(t *testing.T) {
	dir := t.TempDir()
	delivery, patch := filepath.Join(dir, "delivery.json"), filepath.Join(dir, "patch.json")
	initial := `{"schema_version":2,"status":"designing","documents":{"design":{"version":"v1","review_status":"revising"}}}`
	writeFixtureFile(t, delivery, initial)
	writeFixtureFile(t, patch, `{"status":"awaiting_design_review"}`)
	var out, stderr bytes.Buffer
	code := run([]string{"delivery-update", "--delivery", delivery, "--patch", patch,
		"--expected-sha256", fmt.Sprintf("%x", sha256.Sum256([]byte(initial)))}, &out, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "design_checks") || readFixtureFile(t, delivery) != initial {
		t.Fatalf("gate exit %d: %s", code, &stderr)
	}
}

func correctionFixture(t *testing.T) (delivery, commit, original string) {
	t.Helper()
	dir := t.TempDir()
	repo, original := newFixtureRepository(t, dir)
	cmd := exec.Command("git", "-C", repo, "hash-object", "-w", "-t", "commit", "--stdin")
	cmd.Stdin = strings.NewReader("tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\nparent " + original +
		"\nauthor Fixture <fixture@example.test> 1700000001 +0000\ncommitter Fixture <fixture@example.test> 1700000001 +0000\n\nrepair\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("create repair: %v: %s", err, out)
	}
	commit = strings.TrimSpace(string(out))
	if err := exec.Command("git", "-C", repo, "update-ref", "refs/heads/dev-demo", commit).Run(); err != nil {
		t.Fatal(err)
	}
	delivery = filepath.Join(dir, "delivery.json")
	writeFixtureFile(t, delivery, fmt.Sprintf(`{
		"schema_version":2,"status":"verifying","branch":"dev-demo","extension":9007199254740993,
		"repositories":[{"alias":"api","branch":"dev-demo","worktree":%q,"delivery_commit":%q,"extension":9007199254740993}],
		"corrections":[{"id":"C1","task_id":"api","repo":"api","original_task_commit":%q,"parent_commit":%q,
			"commit":null,"review":"review.md","validation":"validation.md","approval_id":"A1","extension":9007199254740993}],
		"approvals":[{"id":"A1","correction_id":"C1","reviewer":"user","at":"today","evidence":"approval.md"}],
		"pushes":[{"id":"original-push","repo":"api","commit":%q}],
		"history":[{"reason":"original"}]
	}`, repo, original, original, original, original))
	return delivery, commit, original
}

func runCorrectionUpdate(t *testing.T, delivery, commit string, extra ...string) (int, string) {
	t.Helper()
	data, err := os.ReadFile(delivery)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"delivery-update", "--delivery", delivery, "--correction", "C1",
		"--commit", commit, "--expected-sha256", fmt.Sprintf("%x", sha256.Sum256(data))}
	var out, stderr bytes.Buffer
	code := run(append(args, extra...), &out, &stderr)
	return code, stderr.String()
}

// Status output and recovery.

func TestStatusResumesWithCurrentApprovedRevision(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	git := func(input string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("", "init", "-q", repo)
	tree := git("", "-C", repo, "hash-object", "-w", "-t", "tree", "--stdin")
	object := func(parent, commitTree string) string {
		header := "tree " + commitTree + "\n"
		if parent != "" {
			header += "parent " + parent + "\n"
		}
		return git(header+"author Fixture <fixture@example.test> 1700000000 +0000\ncommitter Fixture <fixture@example.test> 1700000000 +0000\n\nfixture\n", "-C", repo, "hash-object", "-w", "-t", "commit", "--stdin")
	}
	blob := git("original\n", "-C", repo, "hash-object", "-w", "--stdin")
	originalTree := git("100644 blob "+blob+"\tfeature\n", "-C", repo, "mktree")
	base := object("", tree)
	original := object(base, originalTree)
	repaired := object(original, originalTree)
	baseBlob := git("unrelated\n", "-C", repo, "hash-object", "-w", "--stdin")
	newBaseTree := git("100644 blob "+baseBlob+"\tbaseline\n", "-C", repo, "mktree")
	newBase := object(base, newBaseTree)
	rebasedTree := git("100644 blob "+baseBlob+"\tbaseline\n100644 blob "+blob+"\tfeature\n", "-C", repo, "mktree")
	rebased := object(newBase, rebasedTree)
	changedBlob := git("original \n", "-C", repo, "hash-object", "-w", "--stdin")
	changedTree := git("100644 blob "+baseBlob+"\tbaseline\n100644 blob "+changedBlob+"\tfeature\n", "-C", repo, "mktree")
	changed := object(newBase, changedTree)
	controlDir := filepath.Join(dir, "legacy-control")
	if err := os.Mkdir(controlDir, 0o700); err != nil {
		t.Fatal(err)
	}
	projectPath := filepath.Join(controlDir, "graph.json")
	project := fmt.Sprintf(`{"version":1,"name":"demo","tasks":[
		{"id":"api","repo":%q,"status":"completed","owner":"writer","result":{"commit":%q,"validation":["passed"],"handoff":"contract"}},
		{"id":"sdk","repo":%q,"status":"pending","depends_on":["api"]},
		{"id":"other","repo":%q,"status":"pending"}]}`, repo, original, dir, controlDir)
	writeFixtureFile(t, projectPath, project)
	logPath := filepath.Join(controlDir, "decisions.jsonl")
	log := "{\"id\":\"D1\",\"task_id\":\"sdk\",\"needs_approval\":true}\n"
	writeFixtureFile(t, logPath, log)
	deliveryPath := filepath.Join(dir, "delivery.json")
	delivery := func(pointer, corrections, approvals string) string {
		return fmt.Sprintf(`{"schema_version":2,"name":"demo","status":"developing",
		  "control":{"job":"legacy-control/graph.json"},
		  "repositories":[{"alias":"api","branch":"delivery","worktree":%q,"delivery_commit":%q}],
		  "blockers":[{"id":"B1","reason":"fixed","resolved_at":"yesterday"},{"id":"B2","reason":"verify target"}],
		  "corrections":%s,"approvals":%s}`, repo, pointer, corrections, approvals)
	}
	approval := `{"id":"A1","correction_id":"C1","reviewer":"user","at":"today","evidence":"review.md"}`
	decision := `{"id":"A2","decision_id":"D1","reviewer":"user","at":"today","evidence":["review.md"]}`
	correction := fmt.Sprintf(`[{"id":"C1","task_id":"api","repo":"api","commit":%q,"review":"review.md","validation":"test.md","approval_id":"A1"}]`, repaired)
	rebaseCorrection := fmt.Sprintf(`[{"id":"C1","task_id":"api","repo":"api","original_task_commit":%q,
		"original_baseline_commit":%q,"parent_commit":%q,"commit":%q,"approved_delta_equivalent":true,
		"review":"review.md","validation":"test.md","approval_id":"A1"}]`, original, base, newBase, rebased)
	cases := []struct {
		name, input, consume, source, issue string
		ready                               []string
		pending                             bool
	}{
		{"legacy fallback", delivery("", "[]", "[]"), original, "task_result", "record_delivery_commit", []string{"other"}, true},
		{"repository repair in progress", delivery("", `[{"id":"C2","repo":"api","status":"awaiting_review"}]`, "["+decision+"]"), "", "", "reconcile_correction", []string{"other"}, false},
		{"completed before pointer sync", delivery("", correction, "["+approval+","+decision+"]"), "", "", "reconcile_correction", []string{"other"}, false},
		{"pointer still refers to original", delivery(original, correction, "["+approval+","+decision+"]"), "", "", "reconcile_correction", []string{"other"}, false},
		{"correction approval missing", delivery(repaired, correction, "["+decision+"]"), "", "", "reconcile_correction", []string{"other"}, false},
		{"correction approval still pending", delivery(repaired, correction, "["+strings.Replace(approval, `{"id"`, `{"status":"pending","id"`, 1)+","+decision+"]"), "", "", "reconcile_correction", []string{"other"}, false},
		{"recorded pointer missing in Git", delivery(strings.Repeat("1", 40), "[]", "["+decision+"]"), "", "", "unverified_delivery_commit", []string{"other"}, false},
		{"repaired and approved", delivery(repaired, correction, "["+approval+","+decision+"]"), repaired, "delivery_commit", "", []string{"sdk", "other"}, false},
		{"unapproved rebase", delivery(rebased, rebaseCorrection, "["+decision+"]"), "", "", "reconcile_correction", []string{"other"}, false},
		{"rebase review missing", delivery(rebased, strings.Replace(rebaseCorrection, `"review":"review.md"`, `"review":null`, 1), "["+approval+","+decision+"]"), "", "", "reconcile_correction", []string{"other"}, false},
		{"rebase validation missing", delivery(rebased, strings.Replace(rebaseCorrection, `"validation":"test.md"`, `"validation":null`, 1), "["+approval+","+decision+"]"), "", "", "reconcile_correction", []string{"other"}, false},
		{"rebase equivalence not recorded", delivery(rebased, strings.Replace(rebaseCorrection, `"approved_delta_equivalent":true`, `"approved_delta_equivalent":false`, 1), "["+approval+","+decision+"]"), "", "", "unverified_delivery_commit", []string{"other"}, false},
		{"rebase baseline missing", delivery(rebased, strings.Replace(rebaseCorrection, base, strings.Repeat("2", 40), 1), "["+approval+","+decision+"]"), "", "", "unverified_delivery_commit", []string{"other"}, false},
		{"rebase baseline unrelated", delivery(rebased, strings.Replace(rebaseCorrection, base, changed, 1), "["+approval+","+decision+"]"), "", "", "unverified_delivery_commit", []string{"other"}, false},
		{"changed rebase delta", delivery(changed, strings.Replace(rebaseCorrection, rebased, changed, 1), "["+approval+","+decision+"]"), "", "", "unverified_delivery_commit", []string{"other"}, false},
		{"cancelled rebase", delivery(rebased, strings.Replace(rebaseCorrection, `{"id"`, `{"status":"cancelled","id"`, 1), "["+approval+","+decision+"]"), "", "", "unverified_delivery_commit", []string{"other"}, false},
		{"approved equivalent rebase", delivery(rebased, rebaseCorrection, "["+approval+","+decision+"]"), rebased, "delivery_commit", "", []string{"sdk", "other"}, false},
		{"approved rebase with later repair", delivery(object(rebased, rebasedTree), rebaseCorrection, "["+approval+","+decision+"]"), object(rebased, rebasedTree), "delivery_commit", "", []string{"sdk", "other"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tip := repaired
			if strings.Contains(tc.input, `"approved_delta_equivalent"`) {
				tip = object(rebased, rebasedTree)
			}
			git("", "-C", repo, "update-ref", "refs/heads/delivery", tip)
			tc.input = withDesignGate(t, dir, tc.input)
			writeFixtureFile(t, deliveryPath, tc.input)
			status := readStatusOutput(t, "--delivery", deliveryPath)
			if status.Stage != "developing" || !slices.Equal(status.Ready, tc.ready) || len(status.Blockers) != 1 || (len(status.PendingDecisions) > 0) != tc.pending {
				t.Fatalf("unexpected delivery status: %+v", status)
			}
			if len(status.Revisions) != 1 {
				t.Fatalf("unexpected revisions: %+v", status.Revisions)
			}
			revision := status.Revisions[0]
			if revision.OriginalCommit != original || revision.ConsumeCommit != tc.consume || revision.Source != tc.source || revision.NextAction != tc.issue {
				t.Fatalf("unexpected revision: %+v", revision)
			}
			if readFixtureFile(t, deliveryPath) != tc.input ||
				readFixtureFile(t, projectPath) != project || readFixtureFile(t, logPath) != log {
				t.Fatal("status changed a control file")
			}
		})
	}
	entries, err := os.ReadDir(controlDir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("status created control files or locks: %v (%v)", entries, err)
	}
}

func TestStatusReportsGraphIssuesAndSupportsEarlyDelivery(t *testing.T) {
	dir := t.TempDir()
	delivery := filepath.Join(dir, "delivery.json")
	writeFixtureFile(t, delivery, `{"schema_version":2,"name":"demo","status":"awaiting_design_review","documents":{"design":{"version":"v2","review_status":"awaiting_review"}}}`)
	status := readStatusOutput(t, "--delivery", delivery)
	if status.Stage != "awaiting_design_review" || len(status.Ready) != 0 || len(status.PendingDocuments) != 1 || len(status.GraphIssues) != 0 {
		t.Fatalf("unexpected status before task graph creation: %+v", status)
	}
	project := filepath.Join(dir, "old-graph.json")
	writeFixtureFile(t, project, fmt.Sprintf(`{"name":"demo","version":2,"tasks":[
		{"id":"a","repo":%q,"status":"pending","depends_on":["b","missing"]},
		{"id":"b","repo":%q,"status":"pending","depends_on":["a"]},
		{"id":"b","repo":"relative","status":"pending"},
		{"id":"independent","repo":%q,"status":"pending"}]}`, dir, dir, dir))
	status = readStatusOutput(t, "--delivery", delivery, "--job", project)
	if len(status.Ready) != 0 {
		t.Fatalf("invalid graph exposes ready tasks: %v", status.Ready)
	}
	for _, code := range []string{"unsupported_project_version", "unknown_dependency", "dependency_cycle", "duplicate_task_id", "invalid_worktree_path"} {
		if !slices.ContainsFunc(status.GraphIssues, func(issue struct{ Code string }) bool { return issue.Code == code }) {
			t.Errorf("missing issue %q: %+v", code, status.GraphIssues)
		}
	}
}

type statusOutput struct {
	Stage            string
	Ready            []string
	Blockers         []json.RawMessage
	PendingDocuments []json.RawMessage       `json:"pending_documents"`
	PendingDecisions []json.RawMessage       `json:"pending_decisions"`
	GraphIssues      []struct{ Code string } `json:"graph_issues"`
	Revisions        []struct {
		OriginalCommit string `json:"original_commit"`
		ConsumeCommit  string `json:"consume_commit"`
		Source         string
		NextAction     string `json:"next_action"`
	}
}

func readStatusOutput(t *testing.T, args ...string) statusOutput {
	t.Helper()
	var out, stderr bytes.Buffer
	if code := run(append([]string{"status"}, args...), &out, &stderr); code != 0 {
		t.Fatalf("status exit = %d: %s", code, stderr.String())
	}
	var status statusOutput
	if err := json.Unmarshal(out.Bytes(), &status); err != nil {
		t.Fatalf("decode status: %v\n%s", err, &out)
	}
	return status
}
