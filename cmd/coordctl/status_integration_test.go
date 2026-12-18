package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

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
	writeStatusInput(t, projectPath, project)
	logPath := filepath.Join(controlDir, "decisions.jsonl")
	log := "{\"id\":\"D1\",\"task_id\":\"sdk\",\"needs_approval\":true}\n"
	writeStatusInput(t, logPath, log)
	deliveryPath := filepath.Join(dir, "delivery.json")
	delivery := func(pointer, corrections, approvals string) string {
		return fmt.Sprintf(`{"schema_version":1,"name":"demo","status":"developing",
		  "control":{"project":"legacy-control/graph.json"},
		  "repositories":[{"alias":"api","worktree":%q,"delivery_commit":%q}],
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
			tc.input = withDesignGate(t, dir, tc.input)
			writeStatusInput(t, deliveryPath, tc.input)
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
			if readCoordinationFile(t, deliveryPath) != tc.input ||
				readCoordinationFile(t, projectPath) != project || readCoordinationFile(t, logPath) != log {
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
	writeStatusInput(t, delivery, `{"name":"demo","status":"awaiting_design_review","documents":{"design":{"version":"v2","review_status":"awaiting_review"}}}`)
	status := readStatusOutput(t, "--delivery", delivery)
	if status.Stage != "awaiting_design_review" || len(status.Ready) != 0 || len(status.PendingDocuments) != 1 || len(status.GraphIssues) != 0 {
		t.Fatalf("unexpected status before task graph creation: %+v", status)
	}
	project := filepath.Join(dir, "old-graph.json")
	writeStatusInput(t, project, fmt.Sprintf(`{"name":"demo","version":2,"tasks":[
		{"id":"a","repo":%q,"status":"pending","depends_on":["b","missing"]},
		{"id":"b","repo":%q,"status":"pending","depends_on":["a"]},
		{"id":"b","repo":"relative","status":"pending"},
		{"id":"independent","repo":%q,"status":"pending"}]}`, dir, dir, dir))
	status = readStatusOutput(t, "--delivery", delivery, "--project", project)
	if len(status.Ready) != 0 {
		t.Fatalf("invalid graph exposes ready tasks: %v", status.Ready)
	}
	for _, code := range []string{"unsupported_project_version", "unknown_dependency", "dependency_cycle", "duplicate_task_id", "invalid_worktree_path"} {
		if !slices.ContainsFunc(status.GraphIssues, func(issue struct{ Code string }) bool { return issue.Code == code }) {
			t.Errorf("missing issue %q: %+v", code, status.GraphIssues)
		}
	}
}

func writeStatusInput(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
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
