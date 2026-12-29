package delivery_control

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesignGateRejectsMissingChecksBeforeAdvancement(t *testing.T) {
	for _, edge := range [][2]string{
		{"designing", "awaiting_design_review"}, {"awaiting_design_review", "design_confirmed"}, {"design_confirmed", "preparing_repos"},
		{"preparing_repos", "repos_ready"}, {"repos_ready", "preparing_control"}, {"preparing_control", "control_ready"},
		{"control_ready", "developing"}, {"developing", "verifying"}, {"verifying", "completed"},
	} {
		from, to := edge[0], edge[1]
		t.Run(from+" to "+to, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "delivery.json")
			before := writeJSONFixture(t, path, map[string]any{"schema_version": 2, "status": from})
			err := UpdateDelivery(path, []byte(`{"status":"`+to+`"}`), fixtureHash(before))
			if err == nil || !strings.Contains(err.Error(), "design_checks") {
				t.Fatalf("missing feasibility evidence allowed %s: %v", to, err)
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(before, after) {
				t.Fatal("rejection changed the record")
			}
		})
	}
	for _, patch := range []string{
		`{"documents":{"design":{"review_status":"awaiting_review"}}}`,
		`{"documents":{"design":{"review_status":"awaiting_confirmation"}}}`,
		`{"documents":{"design":{"review_status":"confirmed"}}}`,
		`{"documents":{"design":{"version":"v1","confirmed_version":"v1"}}}`,
	} {
		path := filepath.Join(t.TempDir(), "delivery.json")
		before := writeJSONFixture(t, path, map[string]any{"schema_version": 2, "status": "designing"})
		if err := UpdateDelivery(path, []byte(patch), fixtureHash(before)); err == nil {
			t.Fatalf("document status bypassed the gate: %s", patch)
		}
	}
	t.Run("creation", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "delivery.json")
		if err := UpdateDelivery(path, []byte(`{"status":"developing"}`), "absent"); err == nil {
			t.Fatal("initialization bypassed the gate")
		}
	})
}

func TestUserConfirmedCloseout(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edit  func(map[string]any)
		allow bool
	}{
		{"archive existing delivery", func(map[string]any) {}, true},
		{"ordinary completion", func(p map[string]any) { delete(p, "completion") }, false},
		{"missing confirmation evidence", func(p map[string]any) {
			p["completion"].(map[string]any)["evidence"] = " "
		}, false},
		{"missing confirmation scope", func(p map[string]any) {
			delete(p["completion"].(map[string]any), "scope")
		}, false},
		{"not archived", func(p map[string]any) { delete(p, "control") }, false},
		{"missing report", func(p map[string]any) { p["report"] = "missing.md" }, false},
		{"missing completion time", func(p map[string]any) { delete(p, "completed_at") }, false},
		{"attempt to advance to development", func(p map[string]any) { p["status"] = "developing" }, false},
		{"combined design approval", func(p map[string]any) {
			p["documents"] = map[string]any{"design": map[string]any{"version": "v1", "confirmed_version": "v1"}}
		}, false},
		{"combined design checklist change", func(p map[string]any) {
			p["design_checks"] = map[string]any{}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "delivery.json")
			before := writeJSONFixture(t, path, map[string]any{
				"schema_version": 2, "status": "blocked", "resume_status": "verifying",
				"blockers": []any{map[string]any{"id": "contract", "stage": "design", "reason": "No environment evidence"}},
			})
			writeJSONFixture(t, filepath.Join(dir, "delivery-report.md"), "Confirmed by user; original checks pending.")
			patch := map[string]any{
				"status": "completed", "resume_status": nil, "completed_at": "2026-12-18T17:00:00+08:00",
				"history": json.RawMessage(stageHistoryFixture),
				"report":  "delivery-report.md", "control": map[string]any{"state": "archived"},
				"completion": map[string]any{
					"basis": "user_confirmed_requirement_complete", "evidence": "User confirmed the handoff and closeout.",
					"scope": "Stop local work; integration evidence remains outstanding.",
				},
			}
			tc.edit(patch)
			data, err := json.Marshal(patch)
			if err != nil {
				t.Fatal(err)
			}
			if err := UpdateDelivery(filepath.Join(dir, "new.json"), data, "absent"); err == nil {
				t.Fatal("closeout cannot initialize a delivery")
			}
			err = UpdateDelivery(path, data, fixtureHash(before))
			after, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if !tc.allow {
				if err == nil || !bytes.Equal(before, after) {
					t.Fatalf("update bypassed the gate or changed the record: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var record deliveryRecord
			if err := json.Unmarshal(after, &record); err != nil {
				t.Fatal(err)
			}
			if record.Status != "completed" || record.ResumeStatus != "" || len(record.DesignChecks) != 0 ||
				len(record.Blockers) != 1 || record.Blockers[0].ID != "contract" || record.Blockers[0].ResolvedAt != "" {
				t.Fatalf("closeout altered the historical gate evidence: %s", after)
			}
		})
	}
}

func TestDesignGateEvidenceAndIndependentReview(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*testing.T, string, map[string]any, map[string]any, map[string]any)
	}{
		{"valid", func(*testing.T, string, map[string]any, map[string]any, map[string]any) {}},
		{"pending", func(_ *testing.T, _ string, _ map[string]any, _ map[string]any, item map[string]any) {
			item["status"] = "pending"
		}},
		{"missing items", func(_ *testing.T, _ string, _ map[string]any, checks map[string]any, _ map[string]any) {
			delete(checks, "items")
		}},
		{"null items", func(_ *testing.T, _ string, _ map[string]any, checks map[string]any, _ map[string]any) {
			checks["items"] = nil
		}},
		{"missing evidence", func(_ *testing.T, _ string, _ map[string]any, _ map[string]any, item map[string]any) {
			item["evidence"] = []any{}
		}},
		{"duplicate ID", func(_ *testing.T, _ string, _ map[string]any, checks map[string]any, item map[string]any) {
			checks["items"] = []any{item, item}
		}},
		{"changed design", func(t *testing.T, dir string, _ map[string]any, _ map[string]any, _ map[string]any) {
			writeJSONFixture(t, filepath.Join(dir, "design.md"), "changed")
		}},
		{"changed evidence", func(t *testing.T, dir string, _ map[string]any, _ map[string]any, _ map[string]any) {
			writeJSONFixture(t, filepath.Join(dir, "contract.md"), "changed")
		}},
		{"changed review evidence", func(t *testing.T, dir string, _ map[string]any, _ map[string]any, _ map[string]any) {
			writeJSONFixture(t, filepath.Join(dir, "review.md"), "changed")
		}},
		{"changed version", func(_ *testing.T, _ string, record map[string]any, _ map[string]any, _ map[string]any) {
			record["documents"].(map[string]any)["design"].(map[string]any)["version"] = "v2"
		}},
		{"self review", func(_ *testing.T, _ string, _ map[string]any, checks map[string]any, _ map[string]any) {
			checks["review"].(map[string]any)["reviewer"] = "designer"
		}},
		{"missing review", func(_ *testing.T, _ string, _ map[string]any, checks map[string]any, _ map[string]any) {
			delete(checks, "review")
		}},
		{"stale review", func(_ *testing.T, _ string, _ map[string]any, _ map[string]any, item map[string]any) {
			item["impact"] = "changed"
		}},
		{"invalid review time", func(_ *testing.T, _ string, _ map[string]any, checks map[string]any, _ map[string]any) {
			checks["review"].(map[string]any)["at"] = "today"
		}},
		{"outside evidence", func(t *testing.T, _ string, _ map[string]any, _ map[string]any, item map[string]any) {
			file := filepath.Join(t.TempDir(), "outside.md")
			writeJSONFixture(t, file, "outside")
			item["evidence"] = []any{map[string]any{"path": file, "sha256": fixtureHash([]byte(`"outside"`))}}
		}},
		{"escaping symlink", func(t *testing.T, dir string, _ map[string]any, _ map[string]any, item map[string]any) {
			file := filepath.Join(t.TempDir(), "outside.md")
			writeJSONFixture(t, file, "outside")
			if err := os.Symlink(file, filepath.Join(dir, "link.md")); err != nil {
				t.Fatal(err)
			}
			item["evidence"] = []any{map[string]any{"path": "link.md", "sha256": fixtureHash([]byte(`"outside"`))}}
		}},
		{"directory evidence", func(_ *testing.T, _ string, _ map[string]any, _ map[string]any, item map[string]any) {
			item["evidence"] = []any{map[string]any{"path": ".", "sha256": fixtureHash(nil)}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			record := designFixture(t, dir)
			checks := record["design_checks"].(map[string]any)
			item := checks["items"].([]any)[0].(map[string]any)
			tc.edit(t, dir, record, checks, item)
			switch tc.name {
			case "self review", "missing review", "stale review", "invalid review time":
			default:
				sealDesignFixture(t, checks)
			}
			path := filepath.Join(dir, "delivery.json")
			before := writeJSONFixture(t, path, record)
			err := UpdateDelivery(path, designReviewPatchFixture(t, dir), fixtureHash(before))
			if (err == nil) != (tc.name == "valid") {
				t.Fatalf("gate returned %v", err)
			}
			if err != nil {
				after, _ := os.ReadFile(path)
				if !bytes.Equal(before, after) {
					t.Fatal("rejection changed the record")
				}
			}
		})
	}
}

func TestDesignGateEmptyChecklistNeedsCoverageReview(t *testing.T) {
	dir := t.TempDir()
	record := designFixture(t, dir)
	checks := record["design_checks"].(map[string]any)
	checks["items"] = []any{}
	sealDesignFixture(t, checks)
	path := filepath.Join(dir, "delivery.json")
	before := writeJSONFixture(t, path, record)
	if err := UpdateDelivery(path, designReviewPatchFixture(t, dir), fixtureHash(before)); err != nil {
		t.Fatal(err)
	}
	before, _ = os.ReadFile(path)
	if err := UpdateDelivery(path, []byte(`{"design_checks":{"review":null}}`), fixtureHash(before)); err == nil {
		t.Fatal("empty checklist bypassed independent coverage review")
	}
}

func TestDesignGateReviewBasedOnConsequences(t *testing.T) {
	for _, tc := range []struct {
		name, wantIssue string
	}{
		{"self check with verified evidence", ""},
		{"self check with no prerequisites", ""},
		{"self check without rationale", "review_reason"},
		{"self check with stale draft", "design document"},
		{"self check with pending evidence", "feasibility check is pending"},
		{"self check with changed evidence", "contract.md"},
		{"self check with an approved deferral", "requires independent review"},
		{"self check with a carried review", "review must be absent"},
		{"required review missing", "design_checks.review"},
		{"required review passed", ""},
		{"required review rationale changed", "checks_sha256"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			record := designFixture(t, dir)
			checks := record["design_checks"].(map[string]any)
			item := checks["items"].([]any)[0].(map[string]any)
			required := strings.HasPrefix(tc.name, "required")
			checks["review_required"] = required
			checks["review_reason"] = "An incorrect premise would only require reverting a local change."
			if required {
				checks["review_reason"] = "An incorrect premise would invalidate the external contract."
			}
			delete(checks, "review")
			switch tc.name {
			case "self check with no prerequisites":
				checks["items"] = []any{}
			case "self check without rationale":
				checks["review_reason"] = " "
			case "self check with stale draft", "self check with changed evidence":
				name := "design.md"
				if tc.name == "self check with changed evidence" {
					name = "contract.md"
				}
				if err := os.WriteFile(filepath.Join(dir, name), []byte("unreviewed changes"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "self check with pending evidence":
				item["status"] = "pending"
			case "self check with an approved deferral":
				item["status"], item["approval_id"] = "deferred", "A1"
				record["approvals"] = []any{map[string]any{
					"id": "A1", "stage": "design", "version": "v1", "reviewer": "user",
					"at": "2026-12-17T16:00:00+08:00", "evidence": "Explicit deferral.",
					"design_check_ids": []string{"contract"},
				}}
			case "self check with a carried review", "required review passed":
				sealDesignFixture(t, checks)
			case "required review rationale changed":
				sealDesignFixture(t, checks)
				checks["review_reason"] = "An incorrect premise would prevent a safe rollback."
			}
			path := filepath.Join(dir, "delivery.json")
			before := writeJSONFixture(t, path, record)
			err := UpdateDelivery(path, designReviewPatchFixture(t, dir), fixtureHash(before))
			if tc.wantIssue != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantIssue) {
					t.Fatalf("expected %q, got %v", tc.wantIssue, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("valid gate input rejected: %v", err)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := UpdateDelivery(path, []byte(`{"status":"design_confirmed","history":`+stageHistoryFixture+`}`), fixtureHash(after)); err == nil {
				t.Fatal("readiness bypassed whole-document confirmation")
			}
		})
	}
}

func TestDesignGateTaskWritesRejectLegacyMissingChecks(t *testing.T) {
	dir := t.TempDir()
	path, project := filepath.Join(dir, "delivery.json"), filepath.Join(dir, "project.json")
	writeJSONFixture(t, path, map[string]any{"schema_version": 2, "name": "demo", "status": "developing", "control": map[string]string{"job": project}})
	before := writeJSONFixture(t, project, Project{Version: 1, Name: "demo", Tasks: []Task{{ID: "T1", Repo: dir, Status: "pending"}}})
	if err := NewStore(project).Claim("T1", "writer", path); err == nil || !strings.Contains(err.Error(), "design_checks") {
		t.Fatalf("legacy task bypassed gate: %v", err)
	}
	after, _ := os.ReadFile(project)
	if !bytes.Equal(before, after) {
		t.Fatal("rejected legacy action changed task")
	}
}

func TestDesignGateRelativeDeliveryAcceptsInternalAbsoluteEvidence(t *testing.T) {
	dir := t.TempDir()
	record := designFixture(t, dir)
	checks := record["design_checks"].(map[string]any)
	item := checks["items"].([]any)[0].(map[string]any)
	item["evidence"] = []any{map[string]any{"path": filepath.Join(dir, "contract.md"), "sha256": fixtureHash([]byte("contract.md"))}}
	sealDesignFixture(t, checks)
	path := filepath.Join(dir, "delivery.json")
	before := writeJSONFixture(t, path, record)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(cwd, path)
	if err != nil {
		t.Fatal(err)
	}
	status, err := ReadDeliveryStatus(relative, "")
	if err != nil || len(status.DesignCheckIssues) != 0 {
		t.Fatalf("relative status rejected internal evidence: %+v (%v)", status.DesignCheckIssues, err)
	}
	if err := UpdateDelivery(relative, designReviewPatchFixture(t, dir), fixtureHash(before)); err != nil {
		t.Fatalf("relative update rejected internal evidence: %v", err)
	}
}

func TestDesignGateExplicitDeferralAndKnownBlockers(t *testing.T) {
	for _, name := range []string{"explicit", "generic", "wrong version", "revoked", "missing blocker item", "unresolved verified blocker"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			record := designFixture(t, dir)
			checks := record["design_checks"].(map[string]any)
			item := checks["items"].([]any)[0].(map[string]any)
			item["status"], item["approval_id"], item["evidence"] = "deferred", "A1", []any{}
			approval := map[string]any{"id": "A1", "stage": "design", "version": "v1", "reviewer": "user",
				"at": "2026-12-17T16:00:00+08:00", "evidence": "User explicitly deferred contract for v1.",
				"design_check_ids": []string{"contract"}}
			approvals := confirmFixtureDocuments(record)
			record["approvals"] = append(approvals, approval)
			record["blockers"] = []any{map[string]any{"id": "contract", "stage": "design", "reason": "unverified"}}
			switch name {
			case "generic":
				delete(approval, "design_check_ids")
			case "wrong version":
				approval["version"] = "v0"
			case "revoked":
				approval["status"] = "revoked"
			case "missing blocker item":
				record["blockers"] = []any{map[string]any{"id": "missing", "stage": "design"}}
			case "unresolved verified blocker":
				item["status"] = "verified"
				item["evidence"] = []any{map[string]any{"path": "contract.md", "sha256": fixtureHash([]byte("contract.md"))}}
			}
			sealDesignFixture(t, checks)
			path := filepath.Join(dir, "delivery.json")
			record["status"] = "awaiting_design_review"
			patch := []byte(`{"status":"design_confirmed","history":` + stageHistoryFixture + `}`)
			if name == "explicit" {
				patch = documentConfirmationPatchFixture(t, dir, "design", record, approvals[1])
			}
			before := writeJSONFixture(t, path, record)
			err := UpdateDelivery(path, patch, fixtureHash(before))
			if (err == nil) != (name == "explicit") {
				t.Fatalf("gate returned %v", err)
			}
		})
	}
}

func TestDesignGateMaintenanceAndRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "delivery.json")
	before := writeJSONFixture(t, path, map[string]any{"schema_version": 2, "status": "developing"})
	for _, patch := range []string{`{"cleanup":{"result":"removed"}}`, `{"status":"designing","documents":{"design":{"review_status":"revising"}},"history":` + stageHistoryFixture + `}`} {
		if err := UpdateDelivery(path, []byte(patch), fixtureHash(before)); err != nil {
			t.Fatal(err)
		}
		before, _ = os.ReadFile(path)
	}
	dir := t.TempDir()
	record := designFixture(t, dir)
	record["status"] = "developing"
	path = filepath.Join(dir, "delivery.json")
	before = writeJSONFixture(t, path, record)
	for _, patch := range []string{
		`{"design_checks":null}`, `{"documents":{"design":{"version":"v2"}}}`,
		`{"design_checks":{"items":[]}}`,
		`{"status":"blocked","resume_status":"developing","design_checks":null}`,
	} {
		if err := UpdateDelivery(path, []byte(patch), fixtureHash(before)); err == nil {
			t.Fatalf("protected maintenance bypassed gate: %s", patch)
		}
	}
}

func TestDesignGateTaskWritesRecheckEvidence(t *testing.T) {
	for _, action := range []string{"claim", "complete", "skip"} {
		t.Run(action, func(t *testing.T) {
			dir := t.TempDir()
			record := designFixture(t, dir)
			record["status"] = "developing"
			record["control"] = map[string]any{"job": "project.json"}
			path := filepath.Join(dir, "delivery.json")
			writeJSONFixture(t, path, record)
			state := "pending"
			if action == "complete" {
				state = "claimed"
			}
			project := filepath.Join(dir, "project.json")
			before := writeJSONFixture(t, project, Project{Version: 1, Name: "demo", Tasks: []Task{{ID: "T1", Repo: dir, Status: state, Owner: "writer"}}})
			writeJSONFixture(t, filepath.Join(dir, "contract.md"), "changed")
			store := NewStore(project)
			var err error
			switch action {
			case "claim":
				err = store.Claim("T1", "writer", path)
			case "complete":
				err = store.Complete("T1", "writer", Completion{Commit: strings.Repeat("a", 40), Validation: []string{"test"}, Handoff: "handoff"}, path)
			case "skip":
				err = store.Skip("T1", "not needed", path)
			}
			if err == nil || !strings.Contains(err.Error(), "design_checks") {
				t.Fatalf("mutation missed stale evidence: %v", err)
			}
			after, _ := os.ReadFile(project)
			if !bytes.Equal(before, after) {
				t.Fatal("rejected action changed task")
			}
			status, err := ReadDeliveryStatus(path, "")
			if err != nil {
				t.Fatal(err)
			}
			data, _ := json.Marshal(status)
			if len(status.Ready) != 0 || !bytes.Contains(data, []byte(`"design_check_issues"`)) ||
				!bytes.Contains(data, []byte(`"design_checks_sha256"`)) {
				t.Fatalf("status hid feasibility blockers: %s", data)
			}
		})
	}
}

func TestDesignGateEquivalentDocumentReview(t *testing.T) {
	for _, name := range []string{"valid", "self review", "invalid time", "stale digest", "stale document",
		"missing original review", "missing baseline", "changed item", "changed evidence", "changed report", "wrong result"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			record := designFixture(t, dir)
			record["status"] = "developing"
			record["control"] = map[string]string{"job": "project.json"}
			project := filepath.Join(dir, "project.json")
			writeJSONFixture(t, project, Project{Version: 1, Name: "demo",
				Tasks: []Task{{ID: "T1", Repo: dir, Status: "pending"}}})
			checks := record["design_checks"].(map[string]any)
			if name == "missing baseline" {
				checks["document_sha256"] = ""
				sealDesignFixture(t, checks)
			}
			originalReview, _ := json.Marshal(checks["review"])
			path := filepath.Join(dir, "delivery.json")
			before := writeJSONFixture(t, path, record)
			current := []byte("design.md\n\n")
			if err := os.WriteFile(filepath.Join(dir, "design.md"), current, 0o600); err != nil {
				t.Fatal(err)
			}
			report := writeJSONFixture(t, filepath.Join(dir, "equivalent.md"), "Only blank lines changed.")
			review := map[string]any{
				"document_sha256": fixtureHash(current), "checks_sha256": checks["review"].(map[string]any)["checks_sha256"],
				"reviewer": "independent-editor", "at": "2026-12-17T17:00:00+08:00", "result": "equivalent",
				"evidence": map[string]any{"path": "equivalent.md", "sha256": fixtureHash(report)},
			}
			patch := map[string]any{"design_checks": map[string]any{"document_review": review}}
			switch name {
			case "self review":
				review["reviewer"] = "designer"
			case "invalid time":
				review["at"] = "today"
			case "stale digest":
				review["checks_sha256"] = strings.Repeat("0", 64)
			case "stale document":
				review["document_sha256"] = fixtureHash([]byte("design.md"))
			case "missing original review":
				patch["design_checks"].(map[string]any)["review"] = nil
			case "missing baseline":
				patch["design_checks"].(map[string]any)["document_sha256"] = ""
			case "changed item":
				item := checks["items"].([]any)[0].(map[string]any)
				item["impact"] = "Changed technical conclusion."
				patch["design_checks"].(map[string]any)["items"] = checks["items"]
			case "changed evidence":
				writeJSONFixture(t, filepath.Join(dir, "contract.md"), "Changed contract.")
			case "changed report":
				writeJSONFixture(t, filepath.Join(dir, "equivalent.md"), "Changed report.")
			case "wrong result":
				review["result"] = "passed"
			}
			encoded, _ := json.Marshal(patch)
			err := UpdateDelivery(path, encoded, fixtureHash(before))
			if (err == nil) != (name == "valid") {
				t.Fatalf("equivalent document review returned %v", err)
			}
			after, _ := os.ReadFile(path)
			if name != "valid" {
				if !bytes.Equal(before, after) {
					t.Fatal("rejected document review changed the record")
				}
				return
			}
			var saved map[string]any
			if err := json.Unmarshal(after, &saved); err != nil {
				t.Fatal(err)
			}
			savedChecks := saved["design_checks"].(map[string]any)
			savedReview, _ := json.Marshal(savedChecks["review"])
			if !bytes.Equal(originalReview, savedReview) || savedChecks["document_sha256"] != checks["document_sha256"] {
				t.Fatal("equivalent edit replaced the original feasibility baseline")
			}
			status, err := ReadDeliveryStatus(path, "")
			if err != nil || len(status.DesignCheckIssues) != 0 ||
				status.DesignChecksSHA256 != review["checks_sha256"] || len(status.Ready) != 1 {
				t.Fatalf("equivalent edit invalidated feasibility review: %+v (%v)", status, err)
			}
			if err := NewStore(project).Claim("T1", "writer", path); err != nil {
				t.Fatalf("equivalent edit blocked task writes: %v", err)
			}
			writeJSONFixture(t, filepath.Join(dir, "design.md"), "A later unreviewed edit.")
			status, err = ReadDeliveryStatus(path, "")
			if err != nil || len(status.DesignCheckIssues) == 0 {
				t.Fatalf("later edit reused old equivalence: %+v (%v)", status, err)
			}
		})
	}
}

func TestDesignGateRecordsSafetyChangesWithoutGlobalRollback(t *testing.T) {
	for _, name := range []string{"new blocker", "revoked approval", "same stage", "unscoped blocker",
		"global review invalid", "invalid status", "blocked", "advance", "confirm"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			record := designFixture(t, dir)
			record["status"] = "developing"
			record["control"] = map[string]string{"job": "project.json"}
			project := filepath.Join(dir, "project.json")
			writeJSONFixture(t, project, Project{Version: 1, Name: "demo", Tasks: []Task{
				{ID: "T1", Repo: dir, Status: "pending"},
				{ID: "T2", Repo: t.TempDir(), Status: "pending"},
			}})
			blocker := map[string]any{"id": "new-contract", "stage": "design", "reason": "New prerequisite.",
				"task_ids": []string{"T1"}}
			patch := map[string]any{"blockers": []any{blocker}}
			if name == "invalid status" {
				checks := record["design_checks"].(map[string]any)
				checks["items"].([]any)[0].(map[string]any)["status"] = "unknown"
				blocker["id"] = "contract"
				record["blockers"] = []any{blocker}
				sealDesignFixture(t, checks)
			}
			if name == "revoked approval" {
				checks := record["design_checks"].(map[string]any)
				item := checks["items"].([]any)[0].(map[string]any)
				item["status"], item["approval_id"] = "deferred", "A1"
				approval := map[string]any{"id": "A1", "stage": "design", "version": "v1", "reviewer": "user",
					"at": "2026-12-17T16:00:00+08:00", "evidence": "Explicit deferral.", "design_check_ids": []string{"contract"}}
				record["approvals"] = []any{approval}
				blocker["id"] = "contract"
				record["blockers"] = []any{blocker}
				sealDesignFixture(t, checks)
				copyApproval := make(map[string]any)
				for key, value := range approval {
					copyApproval[key] = value
				}
				copyApproval["status"] = "revoked"
				patch = map[string]any{"approvals": []any{copyApproval}}
			}
			switch name {
			case "same stage":
				patch["status"] = "developing"
			case "unscoped blocker":
				delete(blocker, "task_ids")
			case "blocked":
				patch["status"], patch["resume_status"] = "blocked", "developing"
				patch["history"] = json.RawMessage(stageHistoryFixture)
			case "advance":
				patch["status"] = "verifying"
			case "confirm":
				patch["documents"] = map[string]any{"design": map[string]string{"confirmed_version": "v1"}}
			}
			path := filepath.Join(dir, "delivery.json")
			before := writeJSONFixture(t, path, record)
			if name == "global review invalid" {
				writeJSONFixture(t, filepath.Join(dir, "review.md"), "Changed original review.")
			}
			encoded, _ := json.Marshal(patch)
			err := UpdateDelivery(path, encoded, fixtureHash(before))
			if name == "advance" || name == "confirm" {
				if err == nil {
					t.Fatal("safety change bypassed advancement or confirmation gate")
				}
				return
			}
			if err != nil {
				t.Fatalf("safety change required a global rollback: %v", err)
			}
			status, err := ReadDeliveryStatus(path, "")
			if err != nil || len(status.DesignCheckIssues) == 0 {
				t.Fatalf("safety gap was not diagnosed: %+v (%v)", status, err)
			}
			store := NewStore(project)
			if err := store.Claim("T1", "writer", path); err == nil {
				t.Fatal("affected task ignored a recorded safety gap")
			}
			if name == "blocked" {
				after, _ := os.ReadFile(path)
				if err := UpdateDelivery(path, []byte(`{"status":"developing"}`), fixtureHash(after)); err == nil {
					t.Fatal("resume bypassed the full design gate")
				}
				return
			}
			if name == "unscoped blocker" || name == "global review invalid" || name == "invalid status" {
				if len(status.Ready) != 0 || store.Claim("T2", "other", path) == nil {
					t.Fatal("global gap allowed independent task execution")
				}
				return
			}
			if len(status.Ready) != 1 || status.Ready[0] != "T2" {
				t.Fatalf("local gap blocked independent work: %+v", status.Ready)
			}
			if err := store.Claim("T2", "other", path); err != nil {
				t.Fatalf("independent task was blocked: %v", err)
			}
		})
	}
}
