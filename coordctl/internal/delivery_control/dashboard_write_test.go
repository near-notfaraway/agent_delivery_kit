package delivery_control

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDashboardFactsDoNotAdvanceOnReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "delivery.json")
	if err := UpdateDelivery(path, []byte(`{"name":"demo","large":9007199254740993,"history":`+stageHistoryFixture+`}`), "absent"); err != nil {
		t.Fatal(err)
	}
	read := func() []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	start := read()
	if !bytes.Contains(start, []byte(`"dashboard_format": 2`)) || !bytes.Contains(start, []byte(`"id": "s0"`)) {
		t.Fatalf("missing initial dashboard facts: %s", start)
	}
	for _, version := range []string{"v1", "v2"} {
		if err := UpdateDelivery(path, []byte(`{"documents":{"requirement":{"version":"`+version+`"}}}`), fixtureHash(read())); err != nil {
			t.Fatal(err)
		}
	}
	var record struct {
		History    []json.RawMessage
		Activities []struct {
			Stage string `json:"stage_entry_id"`
		}
	}
	after := read()
	if err := json.Unmarshal(after, &record); err != nil || len(record.History) != 1 || len(record.Activities) != 2 ||
		record.Activities[0].Stage != "s0" || record.Activities[1].Stage != "s0" {
		t.Fatalf("incorrect activity placement: %s (%v)", after, err)
	}
	if err := UpdateDelivery(path, []byte(`{"updated_at":"ignored","large":9007199254740993,"documents":{"requirement":{"version":"v2"}}}`), fixtureHash(after)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(), after) {
		t.Fatal("equivalent patch changed the record")
	}
	feedback := []byte(`{"id":"feedback-2","kind":"review_feedback","summary":"Feedback","evidence":{"n":9007199254740993,"source":"review"}}`)
	if err := UpdateDeliveryWithActivity(path, []byte(`{}`), fixtureHash(after), feedback); err != nil {
		t.Fatal(err)
	}
	final := read()
	replay := []byte(`{"id":"feedback-2","kind":"review_feedback","summary":"Feedback","evidence":{"source":"review","n":9007199254740993}}`)
	if err := UpdateDeliveryWithActivity(path, []byte(`{}`), fixtureHash(final), replay); err != nil || !bytes.Equal(final, read()) {
		t.Fatalf("equivalent feedback was not a no-op: %v", err)
	}
	conflict := bytes.Replace(replay, []byte("9007199254740993"), []byte("9007199254740992"), 1)
	if err := UpdateDeliveryWithActivity(path, []byte(`{}`), fixtureHash(final), conflict); err == nil || !bytes.Equal(final, read()) {
		t.Fatal("conflicting feedback was accepted or partially recorded")
	}
}

func TestDashboardCandidateBindsPreviouslyPublishedBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "delivery.json")
	body := []byte("# Review v1\n")
	digest := fixtureHash(body)
	update := func(patch string) error {
		t.Helper()
		current, err := os.ReadFile(path)
		expected := "absent"
		if err == nil {
			expected = fixtureHash(current)
		}
		return UpdateDelivery(path, []byte(patch), expected)
	}
	for _, patch := range []string{
		`{"name":"demo","history":` + stageHistoryFixture + `}`,
		`{"status":"analyzing_requirement","history":HISTORY}`,
	} {
		if err := update(strings.Replace(patch, "HISTORY", appendDashboardHistory(t, path), 1)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "requirement.md"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	send := `{"status":"awaiting_requirement_review","documents":{"requirement":{"version":"v1","review_status":"awaiting_review","review_candidate":{"version":"v1","content_sha256":"` + digest + `"}}},"history":` + appendDashboardHistory(t, path) + `}`
	if err := update(strings.Replace(send, digest, strings.Repeat("0", 64), 1)); err == nil {
		t.Fatal("accepted incorrect candidate digest")
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	control := filepath.Join(dir, "control")
	outside := t.TempDir()
	if err := os.Symlink(outside, control); err != nil {
		t.Fatal(err)
	}
	if err := update(send); err == nil {
		t.Fatal("accepted a symlink in the snapshot target")
	}
	if err := os.Remove(control); err != nil {
		t.Fatal(err)
	}
	injected := errors.New("record publish failed")
	calls := 0
	snapshot := "control/documents/" + digest + ".md"
	err = updateDelivery(path, []byte(send), fixtureHash(before), nil, func(string, []byte) error {
		calls++
		data, err := os.ReadFile(filepath.Join(dir, snapshot))
		if err != nil || !bytes.Equal(data, body) {
			t.Fatalf("snapshot not published before record: %q (%v)", data, err)
		}
		return injected
	})
	if !errors.Is(err, injected) || calls != 1 {
		t.Fatalf("failed to exercise record publication: %v", err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("failed publication changed the record: %s (%v)", after, err)
	}
	if err := update(send); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "requirement.md"), []byte("# Later working draft\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	at := "2020-01-01T00:00:00Z"
	approve := `{"status":"requirement_confirmed","documents":{"requirement":{"confirmed_version":"v1","review_status":"confirmed"}},"approvals":[{"id":"a1","stage":"requirement","version":"v1","reviewer":"user","at":"` + at + `","evidence":"confirmed","content_sha256":"` + digest + `"}],"history":` + appendDashboardHistory(t, path) + `}`
	if err := update(strings.Replace(approve, digest, strings.Repeat("0", 64), 1)); err == nil {
		t.Fatal("accepted approval for a different digest")
	}
	if err := update(approve); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, snapshot)); err != nil || !bytes.Equal(data, body) {
		t.Fatalf("wrong snapshot: %q (%v)", data, err)
	}
	var saved struct {
		History   []DashboardEvent
		Approvals []struct {
			Path string `json:"document_snapshot"`
		}
	}
	if err := readJSONFile(path, &saved); err != nil || len(saved.History) != 4 || saved.History[3].ApprovalID != "a1" ||
		saved.History[2].ReviewCandidate != (reviewCandidate{Version: "v1", Path: snapshot, Digest: digest}) ||
		len(saved.Approvals) != 1 || saved.Approvals[0].Path != snapshot {
		t.Fatalf("submission or approval was not bound: %+v (%v)", saved, err)
	}
	for _, stage := range []string{"blocked", "requirement_confirmed"} {
		if err := update(`{"status":"` + stage + `","history":` + appendDashboardHistory(t, path) + `}`); err != nil {
			t.Fatalf("could not enter %s without inventing a new approval: %v", stage, err)
		}
	}
	if err := update(`{"status":"analyzing_requirement","documents":{"requirement":{"version":"v2","review_status":"clarifying","review_candidate":null}},"history":` + appendDashboardHistory(t, path) + `}`); err != nil {
		t.Fatalf("could not clear the candidate when returning to drafting: %v", err)
	}
}

func TestDashboardReviewEntryRequiresPendingCandidate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "delivery.json")
	if err := UpdateDelivery(path, []byte(`{"history":`+stageHistoryFixture+`}`), "absent"); err != nil {
		t.Fatal(err)
	}
	update := func(stage string) error {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return UpdateDelivery(path, []byte(`{"status":"`+stage+`","history":`+appendDashboardHistory(t, path)+`}`), fixtureHash(b))
	}
	if err := update("analyzing_requirement"); err != nil {
		t.Fatal(err)
	}
	if err := update("awaiting_requirement_review"); err == nil {
		t.Fatal("entered review without a pending candidate")
	}
}

func appendDashboardHistory(t *testing.T, path string) string {
	t.Helper()
	var record struct{ History []json.RawMessage }
	if err := readJSONFile(path, &record); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	record.History = append(record.History, json.RawMessage(`{"reason":"test","evidence":"fixture"}`))
	data, err := json.Marshal(record.History)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
