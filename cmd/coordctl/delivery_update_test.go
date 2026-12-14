package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDeliveryUpdatePreservesFieldsAndRejectsStaleWrites exercises the complete writer workflow.
func TestDeliveryUpdatePreservesFieldsAndRejectsStaleWrites(t *testing.T) {
	dir := t.TempDir()
	delivery := filepath.Join(dir, "delivery.json")
	patch := filepath.Join(dir, "patch.json")
	initial := `{"name":"demo","status":"init","documents":{"design":{"version":"v1","extension":9007199254740993}},"history":[{"reason":"created"}],"extension":{"enabled":true}}`
	writeStatusInput(t, patch, initial)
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
	before := readCoordinationFile(t, delivery)
	if info, err := os.Stat(delivery + ".lock"); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("canonical lock missing: %v (%v)", info, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".delivery.lock")); !os.IsNotExist(err) {
		t.Fatalf("legacy lock created: %v", err)
	}
	writeStatusInput(t, patch, `{"status":"designing","documents":{"design":{"version":"v2"}}}`)
	call(fmt.Sprintf("%x", sha256.Sum256([]byte(before))), 0)
	after := readCoordinationFile(t, delivery)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(after), &fields); err != nil {
		t.Fatal(err)
	}
	if string(bytes.TrimSpace(fields["status"])) != `"designing"` ||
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
	if readCoordinationFile(t, delivery) != after {
		t.Fatal("rejected write changed the delivery")
	}
}

func correctionFixture(t *testing.T) (delivery, commit, original string) {
	t.Helper()
	dir := t.TempDir()
	repo, original := gateRepository(t, dir)
	cmd := exec.Command("git", "-C", repo, "hash-object", "-w", "-t", "commit", "--stdin")
	cmd.Stdin = strings.NewReader("tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\nparent " + original +
		"\nauthor Fixture <fixture@example.test> 1700000001 +0000\ncommitter Fixture <fixture@example.test> 1700000001 +0000\n\nrepair\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("create repair: %v: %s", err, out)
	}
	commit = strings.TrimSpace(string(out))
	delivery = filepath.Join(dir, "delivery.json")
	writeStatusInput(t, delivery, fmt.Sprintf(`{
		"status":"verifying","branch":"dev-demo","extension":9007199254740993,
		"repositories":[{"repo":"api","worktree":%q,"delivery_commit":%q,"extension":9007199254740993}],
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

func TestDeliveryUpdateRecordsCorrectionAndPushWithoutReplacingHistory(t *testing.T) {
	delivery, commit, original := correctionFixture(t)
	project := filepath.Join(filepath.Dir(delivery), "project.json")
	writeStatusInput(t, project, `{"version":1,"tasks":[{"result":{"commit":"original"}}]}`)
	push := filepath.Join(filepath.Dir(delivery), "push.json")
	writeStatusInput(t, push, fmt.Sprintf(`{"repo":"api","remote":"origin","ref":"refs/heads/dev-demo",
		"commit":%q,"remote_commit":%q,"purpose":"delivery","result":"pushed","verified_at":"2026-12-11T17:00:00+08:00"}`, commit, commit))
	for i := 0; i < 2; i++ {
		if i == 1 {
			data := strings.Replace(readCoordinationFile(t, push), `"origin"`, `"ori\u0067in"`, 1)
			data = strings.Replace(data, `"pushed"`, `"already_synced"`, 1)
			data = strings.Replace(data, `"purpose":"delivery"`, `"purpose":"deployment_validation"`, 1)
			writeStatusInput(t, push, data)
		}
		if code, message := runCorrectionUpdate(t, delivery, commit, "--push-evidence", "push.json"); code != 0 {
			t.Fatalf("record correction: exit %d: %s", code, message)
		}
	}
	after := readCoordinationFile(t, delivery)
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
	if readCoordinationFile(t, project) != `{"version":1,"tasks":[{"result":{"commit":"original"}}]}` {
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
			data := strings.Replace(readCoordinationFile(t, delivery), change.from, change.to, 1)
			if change.name == "empty approval identity" {
				data = strings.Replace(data, `"id":"A1"`, `"id":""`, 1)
			}
			writeStatusInput(t, delivery, data)
			var extra []string
			if change.name == "stale version" {
				extra = []string{"--expected-sha256", strings.Repeat("0", 64)}
			}
			if code, message := runCorrectionUpdate(t, delivery, commit, extra...); code != 1 {
				t.Fatalf("expected rejection, exit %d: %s", code, message)
			}
			if readCoordinationFile(t, delivery) != data {
				t.Fatal("rejected correction changed the record")
			}
		})
	}
	t.Run("mismatched remote commit", func(t *testing.T) {
		delivery, commit, original := correctionFixture(t)
		before := readCoordinationFile(t, delivery)
		writeStatusInput(t, filepath.Join(filepath.Dir(delivery), "push.json"), fmt.Sprintf(
			`{"repo":"api","commit":%q,"remote_commit":%q,"result":"pushed"}`, commit, original))
		if code, message := runCorrectionUpdate(t, delivery, commit, "--push-evidence", "push.json"); code != 1 {
			t.Fatalf("expected rejection, exit %d: %s", code, message)
		}
		if readCoordinationFile(t, delivery) != before {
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
			writeStatusInput(t, delivery, tc.initial)
			writeStatusInput(t, patch, tc.patch)
			expected := tc.expected
			if expected == "" {
				expected = fmt.Sprintf("%x", sha256.Sum256([]byte(tc.initial)))
			}
			var out, stderr bytes.Buffer
			code := run([]string{"delivery-update", "--delivery", delivery, "--patch", patch, "--expected-sha256", expected}, &out, &stderr)
			if code != 1 || !strings.Contains(stderr.String(), tc.message) {
				t.Fatalf("exit = %d, stderr = %q", code, &stderr)
			}
			if readCoordinationFile(t, delivery) != tc.initial {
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
	initial := `{"status":"init","remove":1,"nested":{"keep":true,"remove":1},"history":[{"id":"old"}],"scalar":1}`
	writeStatusInput(t, delivery, initial)
	writeStatusInput(t, patch, `{"remove":null,"nested":{"remove":null,"new":2},"history":[{"id":"old"},{"id":"new"}],"scalar":{"added":true}}`)
	var out, stderr bytes.Buffer
	args := []string{"delivery-update", "--delivery", delivery, "--patch", patch, "--expected-sha256", fmt.Sprintf("%x", sha256.Sum256([]byte(initial)))}
	if code := run(args, &out, &stderr); code != 0 {
		t.Fatalf("exit = %d: %s", code, &stderr)
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(readCoordinationFile(t, delivery)), &record); err != nil {
		t.Fatal(err)
	}
	if _, exists := record["remove"]; exists {
		t.Fatal("null did not remove the field")
	}
	nested, ok := record["nested"].(map[string]any)
	if !ok || len(nested) != 2 || nested["keep"] != true || nested["new"] != float64(2) {
		t.Fatalf("nested object = %#v", record["nested"])
	}
	history, ok := record["history"].([]any)
	if !ok || len(history) != 2 {
		t.Fatalf("history = %#v", record["history"])
	}
	scalar, ok := record["scalar"].(map[string]any)
	if !ok || scalar["added"] != true {
		t.Fatalf("scalar = %#v", record["scalar"])
	}
}
