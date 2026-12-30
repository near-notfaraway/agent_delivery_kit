package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixtureFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFixtureFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// newFixtureRepository creates a local commit without invoking user commit hooks.
func newFixtureRepository(t *testing.T, dir string) (string, string) {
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
	git("", "init", "-q", "-b", "delivery", repo)
	tree := git("", "-C", repo, "hash-object", "-w", "-t", "tree", "--stdin")
	commit := git("tree "+tree+"\nauthor Fixture <fixture@example.test> 1700000000 +0000\ncommitter Fixture <fixture@example.test> 1700000000 +0000\n\nfixture\n",
		"-C", repo, "hash-object", "-w", "-t", "commit", "--stdin")
	git("", "-C", repo, "update-ref", "refs/heads/delivery", commit)
	return repo, commit
}

// writeTaskDeliveryFixture registers the fixture's actual graph for task operations.
func writeTaskDeliveryFixture(t *testing.T, project string, repositories ...map[string]string) string {
	t.Helper()
	delivery := filepath.Join(filepath.Dir(project), "delivery.json")
	data, err := json.Marshal(map[string]any{"schema_version": 2, "name": "demo", "status": "developing", "control": map[string]string{"job": project}, "repositories": repositories})
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, delivery, withDesignGate(t, filepath.Dir(project), string(data)))
	return delivery
}

func fixtureRepoRecord(repo, base string) map[string]string {
	return map[string]string{"alias": "api", "worktree": repo, "branch": "delivery", "base_commit": base}
}

// withDesignGate supplies independent coverage evidence for fixtures without external design prerequisites.
func withDesignGate(t *testing.T, dir, input string) string {
	t.Helper()
	var record map[string]any
	if err := json.Unmarshal([]byte(input), &record); err != nil {
		t.Fatal(err)
	}
	record["schema_version"] = 2
	hash := func(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }
	writeFixtureFile(t, filepath.Join(dir, "design.md"), "Fixture design without external prerequisites.")
	writeFixtureFile(t, filepath.Join(dir, "design-review.md"), "Independent review confirms no prerequisite checks are needed.")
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
