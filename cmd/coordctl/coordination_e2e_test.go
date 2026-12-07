package main

import (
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

func TestCoordinationAcrossProcesses(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "coordctl")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build coordctl: %v\n%s", err, out)
	}

	t.Run("delivery writers reject concurrent stale patches", func(t *testing.T) {
		dir := t.TempDir()
		delivery := filepath.Join(dir, "delivery.json")
		initial := `{"name":"demo","status":"init","history":[{"id":"original"}]}`
		writeStatusInput(t, delivery, initial)
		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(dir, alias); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		results := make(chan error, 2)
		for i, path := range []string{delivery, filepath.Join(alias, "delivery.json")} {
			patch := filepath.Join(dir, fmt.Sprintf("patch-%d.json", i))
			writeStatusInput(t, patch, fmt.Sprintf(`{"history":[{"id":"original"},{"id":"writer-%d"}]}`, i))
			go func() {
				<-start
				results <- exec.Command(binary, "delivery-update", "--delivery", path, "--patch", patch,
					"--expected-sha256", fmt.Sprintf("%x", sha256.Sum256([]byte(initial)))).Run()
			}()
		}
		close(start)
		successes := 0
		for range 2 {
			if err := <-results; err == nil {
				successes++
			}
		}
		if successes != 1 {
			t.Fatalf("successful delivery writers = %d, want 1", successes)
		}
		after := readCoordinationFile(t, delivery)
		if !strings.Contains(after, "original") || strings.Count(after, "writer-") != 1 {
			t.Fatalf("history lost or overwritten: %s", after)
		}
	})

	t.Run("complete preserves the first result", func(t *testing.T) {
		project, call := newCoordinationFixture(t, binary)
		call(true, "claim", "--task", "first", "--owner", "agent")
		args := []string{"--task", "first", "--owner", "agent", "--validation", "passed", "--handoff", "v1", "--commit", coordinationCommit(t, project)}
		call(true, "complete", args...)
		before := readCoordinationFile(t, project)
		call(true, "complete", args...)
		args[len(args)-1] = "replacement"
		call(false, "complete", args...)
		if after := readCoordinationFile(t, project); after != before {
			t.Fatalf("complete replay changed the first result:\n%s", after)
		}
	})

	t.Run("changed delivery conditions block writes and recover after approval", func(t *testing.T) {
		project, call := newCoordinationFixture(t, binary)
		delivery := filepath.Join(filepath.Dir(project), "delivery.json")
		call(true, "claim", "--task", "first", "--owner", "agent")
		call(true, "decide", "--id", "D1", "--task", "first", "--original", "old", "--problem", "contract changed", "--choice", "new", "--needs-approval")
		before := readCoordinationFile(t, project)
		args := []string{"--task", "first", "--owner", "agent", "--validation", "passed", "--handoff", "v1", "--commit", coordinationCommit(t, project)}
		if out := call(false, "complete", args...); !strings.Contains(out, "decision_pending") {
			t.Fatalf("completion did not reject the new decision: %s", out)
		}
		if readCoordinationFile(t, project) != before {
			t.Fatal("pending decision changed task state")
		}
		call(true, "claim", "--task", "independent", "--owner", "other")
		patch := filepath.Join(filepath.Dir(project), "approval.json")
		writeStatusInput(t, patch, `{"approvals":[{"id":"A1","decision_id":"D1","reviewer":"user","at":"today","evidence":"review.md"}]}`)
		snapshot := readCoordinationFile(t, delivery)
		if out, err := exec.Command(binary, "delivery-update", "--delivery", delivery, "--patch", patch,
			"--expected-sha256", fmt.Sprintf("%x", sha256.Sum256([]byte(snapshot)))).CombinedOutput(); err != nil {
			t.Fatalf("record approval: %v\n%s", err, out)
		}
		invalid := append([]string{}, args...)
		invalid[len(invalid)-1] = strings.Repeat("1", 40)
		before = readCoordinationFile(t, project)
		if out := call(false, "complete", invalid...); !strings.Contains(out, "unverified_completion_commit") {
			t.Fatalf("completion did not reject invalid Git object: %s", out)
		}
		if readCoordinationFile(t, project) != before {
			t.Fatal("invalid commit changed task state")
		}
		call(true, "complete", args...)
		// A later unresolved decision must not turn an exact completion replay into a write.
		call(true, "decide", "--id", "D2", "--task", "first", "--original", "new", "--problem", "later repair", "--choice", "repair", "--needs-approval")
		before = readCoordinationFile(t, project)
		call(true, "complete", args...)
		if readCoordinationFile(t, project) != before {
			t.Fatal("exact replay changed original evidence")
		}
	})

	t.Run("upstream repairs block downstream until cancelled", func(t *testing.T) {
		dir := t.TempDir()
		repo, commit := gateRepository(t, dir)
		project := filepath.Join(dir, "project.json")
		writeStatusInput(t, project, fmt.Sprintf(`{"version":1,"name":"demo","tasks":[
			{"id":"api","repo":%q,"status":"pending"},
			{"id":"sdk","repo":%q,"status":"pending","depends_on":["api"]}]}`, repo, dir))
		delivery := writeGateDelivery(t, project)
		call := func(success bool, command string, args ...string) string {
			t.Helper()
			out, err := exec.Command(binary, append([]string{command, "--project", project, "--delivery", delivery}, args...)...).CombinedOutput()
			if (err == nil) != success {
				t.Fatalf("%s: success = %t, want %t: %s", command, err == nil, success, out)
			}
			return string(out)
		}
		call(true, "claim", "--task", "api", "--owner", "writer")
		call(true, "complete", "--task", "api", "--owner", "writer", "--commit", commit, "--validation", "passed", "--handoff", "contract")
		before := readCoordinationFile(t, project)
		patch := filepath.Join(dir, "repair.json")
		for _, status := range []string{"awaiting_review", "cancelled"} {
			snapshot := readCoordinationFile(t, delivery)
			writeStatusInput(t, patch, fmt.Sprintf(`{"corrections":[{"id":"C1","task_id":"api","status":%q}]}`, status))
			if out, err := exec.Command(binary, "delivery-update", "--delivery", delivery, "--patch", patch,
				"--expected-sha256", fmt.Sprintf("%x", sha256.Sum256([]byte(snapshot)))).CombinedOutput(); err != nil {
				t.Fatalf("record repair: %v\n%s", err, out)
			}
			allowed := status == "cancelled"
			out := call(allowed, "claim", "--task", "sdk", "--owner", "consumer")
			if !allowed && (!strings.Contains(out, "dependency_revision_unavailable") || readCoordinationFile(t, project) != before) {
				t.Fatalf("repair gate did not preserve task state: %s", out)
			}
		}
	})

	t.Run("skip rejects active and completed tasks", func(t *testing.T) {
		project, call := newCoordinationFixture(t, binary)
		call(true, "claim", "--task", "first", "--owner", "agent")
		before := readCoordinationFile(t, project)
		call(false, "skip", "--task", "first", "--reason", "obsolete")
		if after := readCoordinationFile(t, project); after != before {
			t.Fatalf("skip changed the active task:\n%s", after)
		}
		call(true, "complete", "--task", "first", "--owner", "agent", "--validation", "passed", "--handoff", "v1", "--commit", coordinationCommit(t, project))
		before = readCoordinationFile(t, project)
		call(false, "skip", "--task", "first", "--reason", "obsolete")
		if after := readCoordinationFile(t, project); after != before {
			t.Fatalf("skip changed the completed task:\n%s", after)
		}
	})

	t.Run("decision replays append only one record", func(t *testing.T) {
		project, call := newCoordinationFixture(t, binary)
		args := []string{"--project", project, "--id", "D1", "--task", "first", "--original", "old", "--problem", "problem", "--choice", "new"}
		start := make(chan struct{})
		results := make(chan error, 2)
		for range 2 {
			go func() {
				<-start
				results <- exec.Command(binary, append([]string{"decide"}, args...)...).Run()
			}()
		}
		close(start)
		for range 2 {
			if err := <-results; err != nil {
				t.Errorf("identical decision failed: %v", err)
			}
		}
		args[len(args)-1] = "different"
		call(false, "decide", args[2:]...)
		if log := readCoordinationFile(t, filepath.Join(filepath.Dir(project), "decisions.jsonl")); strings.Count(log, "\n") != 1 || !strings.Contains(log, `"choice":"new"`) {
			t.Fatalf("decision log = %q, want only the original decision", log)
		}
	})

	t.Run("aliases of one worktree cannot be claimed concurrently", func(t *testing.T) {
		project, call := newCoordinationFixture(t, binary)
		start := make(chan struct{})
		results := make(chan string, 2)
		for _, task := range []string{"first", "alias"} {
			go func() {
				<-start
				if err := exec.Command(binary, "claim", "--project", project, "--delivery", filepath.Join(filepath.Dir(project), "delivery.json"), "--task", task, "--owner", task).Run(); err != nil {
					results <- ""
					return
				}
				results <- task
			}()
		}
		close(start)
		winners := slices.DeleteFunc([]string{<-results, <-results}, func(task string) bool { return task == "" })
		if len(winners) != 1 {
			t.Fatalf("successful claims = %v, want exactly one", winners)
		}
		readReady := func(want ...string) {
			t.Helper()
			var summary struct{ Ready []string }
			if err := json.Unmarshal([]byte(call(true, "summary")), &summary); err != nil || !slices.Equal(summary.Ready, want) {
				t.Fatalf("ready = %v, want %v (decode: %v)", summary.Ready, want, err)
			}
		}
		readReady("independent")
		winner := winners[0]
		call(true, "complete", "--task", winner, "--owner", winner, "--validation", "passed", "--handoff", "v1", "--commit", coordinationCommit(t, project))
		if winner == "first" {
			readReady("alias", "independent")
		} else {
			readReady("first", "independent")
		}
	})
}

// newCoordinationFixture sets up an isolated task graph and its CLI caller.
func newCoordinationFixture(t *testing.T, binary string) (string, func(bool, string, ...string) string) {
	t.Helper()
	dir := t.TempDir()
	repo, commit := gateRepository(t, dir)
	writeStatusInput(t, filepath.Join(dir, "commit"), commit)
	child := filepath.Join(repo, "child")
	if err := os.MkdirAll(child, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Symlink(child, alias); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(dir, "project.json")
	fixture := map[string]any{"version": 1, "name": "demo", "tasks": []map[string]string{
		{"id": "first", "repo": repo, "status": "pending"},
		{"id": "alias", "repo": alias + "/..", "status": "pending"},
		{"id": "independent", "repo": filepath.Join(dir, "other"), "status": "pending"},
	}}
	data, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(project, data, 0o600); err != nil {
		t.Fatal(err)
	}
	delivery := writeGateDelivery(t, project)
	return project, func(success bool, command string, args ...string) string {
		t.Helper()
		base := []string{command, "--project", project}
		if command == "claim" || command == "complete" || command == "skip" {
			base = append(base, "--delivery", delivery)
		}
		out, err := exec.Command(binary, append(base, args...)...).CombinedOutput()
		if (err == nil) != success {
			t.Errorf("%s %v: success = %t, want %t (%v)\n%s", command, args, err == nil, success, err, out)
		}
		return string(out)
	}
}

func coordinationCommit(t *testing.T, project string) string {
	t.Helper()
	return readCoordinationFile(t, filepath.Join(filepath.Dir(project), "commit"))
}

func readCoordinationFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
