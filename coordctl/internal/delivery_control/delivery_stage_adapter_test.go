package delivery_control

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func confirmFixtureDocuments(record map[string]any) []map[string]any {
	docs := record["documents"].(map[string]any)
	docs["requirement"] = map[string]any{"path": "requirement.md", "version": "r1", "confirmed_version": "r1", "review_status": "confirmed"}
	design := docs["design"].(map[string]any)
	design["review_status"], design["confirmed_version"] = "confirmed", "v1"
	approvals := []map[string]any{
		{"stage": "requirement", "version": "r1", "reviewer": "user", "at": "2026-12-17T16:00:00+08:00", "evidence": "requirement approval"},
		{"stage": "design", "version": "v1", "requirement_version": "r1", "reviewer": "user", "at": "2026-12-17T16:00:00+08:00", "evidence": "design approval"},
	}
	record["approvals"] = approvals
	return approvals
}

func TestDeliveryStageEvidence(t *testing.T) {
	repoPath := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repoPath, "-c", "user.name=Test", "-c", "user.email=test@example.test"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "delivery")
	git("commit", "-qm", "base", "--allow-empty")
	base := git("rev-parse", "HEAD")
	git("commit", "-qm", "delivery", "--allow-empty")
	current := git("rev-parse", "HEAD")
	git("checkout", "-qb", "other")
	git("commit", "-qm", "other", "--allow-empty")
	unrelated := git("rev-parse", "HEAD")
	git("checkout", "-q", "delivery")

	t.Run("current pointer must belong to delivery branch", func(t *testing.T) {
		dir := t.TempDir()
		repo := repositoryRecord{Alias: "api", Worktree: repoPath, Branch: "delivery", BaseCommit: base, DeliveryCommit: current}
		record := designFixture(t, dir)
		record["status"], record["repositories"] = "developing", []repositoryRecord{repo}
		path := filepath.Join(dir, "delivery.json")
		before := writeJSONFixture(t, path, record)
		repo.DeliveryCommit = unrelated
		patch, _ := json.Marshal(map[string]any{"repositories": []repositoryRecord{repo}})
		if err := UpdateDelivery(path, patch, fixtureHash(before)); err == nil {
			t.Error("published sibling branch revision")
		}
		task := Task{ID: "api", Repo: repoPath, Status: "completed", Result: &Completion{Commit: current}}
		if got := readRevision(task, []Task{task}, deliveryRecord{Repositories: []repositoryRecord{repo}}); got.ConsumeCommit != "" {
			t.Error("off-branch revision was consumable")
		}
	})

	for _, tc := range []struct{ name, from, to, wantError string }{
		{"requirement approved", "awaiting_requirement_review", "requirement_confirmed", ""},
		{"outdated requirement approval", "awaiting_requirement_review", "requirement_confirmed", "requirement approval"},
		{"decision is not document approval", "awaiting_requirement_review", "requirement_confirmed", "requirement approval"},
		{"design approved", "awaiting_design_review", "design_confirmed", ""},
		{"design approved against stale requirement", "awaiting_design_review", "design_confirmed", "requirement confirmation"},
		{"design basis is stale despite two approvals", "awaiting_design_review", "design_confirmed", "design requirement baseline"},
		{"design basis missing at repository preparation", "design_confirmed", "preparing_repos", "design requirement baseline"},
		{"deferral is not design approval", "awaiting_design_review", "design_confirmed", "design approval"},
		{"prepared branch contains pinned baseline", "preparing_repos", "repos_ready", ""},
		{"legacy repository identifier", "preparing_repos", "repos_ready", "requires an alias"},
		{"legacy worktree field", "preparing_repos", "repos_ready", "worktree"},
		{"legacy baseline field", "preparing_repos", "repos_ready", "baseline"},
		{"wrong branch", "preparing_repos", "repos_ready", "branch"},
		{"baseline is outside current branch", "preparing_repos", "repos_ready", "baseline"},
		{"missing worktree", "preparing_repos", "repos_ready", "worktree"},
		{"final round on current revisions", "verifying", "completed", ""},
		{"skipped task does not certify off-branch repository", "verifying", "completed", "unverified_delivery_commit"},
		{"historical deferral result with current revisions", "verifying", "completed", ""},
		{"missing final round reference", "verifying", "completed", "completion.validation_round"},
		{"final round on stale revision", "verifying", "completed", "current delivery revisions"},
		{"final round omits a repository", "verifying", "completed", "current delivery revisions"},
		{"partial result is not a pass", "verifying", "completed", "successful"},
		{"ambiguous named final round", "verifying", "completed", "duplicate"},
		{"no final report", "verifying", "completed", "report"},
		{"unapproved decision remains", "verifying", "completed", "decision_pending"},
		{"approved decision permits completion", "verifying", "completed", ""},
		{"new pending decision and completion cannot both win", "verifying", "completed", ""},
		{"final approval not bound to current revisions", "verifying", "completed", "final approval"},
		{"final approval was revoked", "verifying", "completed", "final approval"},
		{"task still pending at completion", "verifying", "completed", "still pending"},
		{"task result outside delivery revision", "developing", "verifying", "unverified_delivery_commit"},
		{"same stage can preserve incomplete historical evidence", "completed", "completed", ""},
		{"completed revision cannot drift", "completed", "completed", "completed"},
		{"completed round cannot disappear", "completed", "completed", "completed"},
		{"completed revisions cannot be reapproved in place", "completed", "completed", "completed"},
		{"completed can record archive location", "completed", "completed", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			record := designFixture(t, dir)
			record["status"] = tc.from
			approvals := confirmFixtureDocuments(record)
			repo := map[string]any{"alias": "api", "worktree": repoPath, "base_commit": base, "branch": "delivery", "delivery_commit": current}
			record["repositories"] = []any{repo, map[string]string{"alias": "reference", "role": "read_only_reference"}}
			commits := map[string]string{"api": current}
			round := map[string]any{"id": "round-2", "result": "passed", "evidence": "validation/final.md", "commits": commits}
			validation := map[string]any{"rounds": []any{map[string]any{"id": "historical", "commits": []any{"old"}, "result": "failed"}, round}}
			record["integration_validation"] = validation
			record["report"] = "delivery-report.md"
			if err := os.WriteFile(filepath.Join(dir, "delivery-report.md"), []byte("report"), 0o600); err != nil {
				t.Fatal(err)
			}
			finalApproval := map[string]any{"id": "final", "stage": "completion", "validation_round": "round-2",
				"commits": map[string]string{"api": current}, "reviewer": "user", "at": "2026-12-17T16:00:00+08:00", "evidence": "user confirmation"}
			record["approvals"] = append(approvals, finalApproval)
			record["completion"] = map[string]any{"validation_round": "round-2", "approval_id": "final"}
			// Use a valid terminal graph unless the case exercises its evidence.
			task := Task{ID: "a", Repo: repoPath, Status: "completed", Result: &Completion{Commit: base}}
			switch tc.name {
			case "skipped task does not certify off-branch repository":
				task.Status, task.Result = "skipped", nil
				repo["delivery_commit"], commits["api"] = unrelated, unrelated
				finalApproval["commits"] = commits
			case "outdated requirement approval":
				approvals[0]["version"] = "r0"
			case "decision is not document approval":
				approvals[0]["decision_id"] = "D1"
			case "design approved against stale requirement":
				record["documents"].(map[string]any)["requirement"].(map[string]any)["version"] = "r2"
			case "design basis is stale despite two approvals":
				approvals[1]["requirement_version"] = "r0"
			case "design basis missing at repository preparation":
				delete(approvals[1], "requirement_version")
			case "deferral is not design approval":
				approvals[1]["design_check_ids"] = []string{"contract"}
			case "legacy repository identifier":
				repo["repo"] = repo["alias"]
				delete(repo, "alias")
			case "legacy worktree field":
				repo["worktree_path"] = repoPath
				delete(repo, "worktree")
			case "legacy baseline field":
				repo["baseline_commit"] = base
				delete(repo, "base_commit")
			case "wrong branch":
				repo["branch"] = "other"
			case "baseline is outside current branch":
				repo["base_commit"] = unrelated
			case "missing worktree":
				repo["worktree"] = filepath.Join(dir, "missing")
			case "historical deferral result with current revisions":
				round["result"] = "passed_with_approved_deferral"
			case "missing final round reference":
				delete(record, "completion")
			case "final round on stale revision":
				commits["api"] = base
			case "final round omits a repository":
				record["repositories"] = []any{repo, map[string]string{"alias": "web", "delivery_commit": current}}
			case "partial result is not a pass":
				round["result"] = "partial_pass"
			case "ambiguous named final round":
				validation["rounds"] = []any{round, round}
			case "no final report":
				delete(record, "report")
			case "unapproved decision remains", "approved decision permits completion":
				if err := os.WriteFile(filepath.Join(dir, "decisions.jsonl"), []byte(`{"id":"D1","task_id":"a","needs_approval":true}`+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				if tc.name == "approved decision permits completion" {
					record["approvals"] = append(record["approvals"].([]map[string]any), map[string]any{
						"decision_id": "D1", "reviewer": "user", "at": "2026-12-17T16:00:00+08:00", "evidence": "approved decision",
					})
				}
			case "final approval not bound to current revisions":
				finalApproval["commits"] = map[string]string{"api": base}
			case "final approval was revoked":
				finalApproval["status"] = "revoked"
			case "task still pending at completion":
				task.Status, task.Result = "pending", nil
			case "task result outside delivery revision":
				task.Result.Commit = unrelated
			case "same stage can preserve incomplete historical evidence":
				delete(record, "integration_validation")
			}
			record["control"] = map[string]string{"job": "job.json"}
			writeJSONFixture(t, filepath.Join(dir, "job.json"), Project{Version: 1, Name: "demo", Tasks: []Task{task}})
			path := filepath.Join(dir, "delivery.json")
			patch := []byte(`{"status":"` + tc.to + `","history":` + stageHistoryFixture + `}`)
			switch tc.name {
			case "requirement approved":
				patch = documentConfirmationPatchFixture(t, dir, "requirement", record, approvals[0])
			case "design approved":
				patch = documentConfirmationPatchFixture(t, dir, "design", record, approvals[1])
			case "same stage can preserve incomplete historical evidence":
				patch = []byte(`{"note":"historic fact"}`)
			case "completed revision cannot drift", "completed revisions cannot be reapproved in place":
				update := map[string]any{"repositories": []any{map[string]string{"alias": "api", "worktree": repoPath, "delivery_commit": unrelated}}}
				if tc.name == "completed revisions cannot be reapproved in place" {
					replacement := map[string]string{"api": unrelated}
					newApproval := maps.Clone(finalApproval)
					newApproval["id"], newApproval["commits"], newApproval["validation_round"] = "replacement", replacement, "new-round"
					update["approvals"] = append(record["approvals"].([]map[string]any), newApproval)
					update["integration_validation"] = map[string]any{"rounds": []any{round, map[string]any{"id": "new-round", "result": "passed", "evidence": "new.md", "commits": replacement}}}
					update["completion"] = map[string]string{"approval_id": "replacement", "validation_round": "new-round"}
				}
				patch, _ = json.Marshal(update)
			case "completed round cannot disappear":
				patch = []byte(`{"integration_validation":null}`)
			case "completed can record archive location":
				patch = []byte(`{"control":{"state":"archived"},"archive_location":"archive/"}`)
			}
			before := writeJSONFixture(t, path, record)
			if tc.name == "new pending decision and completion cannot both win" {
				added := make(chan error, 1)
				start := make(chan struct{})
				decision := Decision{ID: "racing", TaskID: "a", NeedsApproval: true}
				store := NewStore(filepath.Join(dir, "job.json"))
				go func() {
					<-start
					added <- store.AddDecision(decision, path)
				}()
				close(start)
				completionErr := UpdateDelivery(path, patch, fixtureHash(before))
				decisionErr := <-added
				switch {
				case completionErr == nil && decisionErr != nil && strings.Contains(decisionErr.Error(), "completed"):
					if err := store.AddDecision(decision, path); err == nil {
						t.Fatal("accepted a decision after completion")
					}
				case decisionErr == nil && completionErr != nil && strings.Contains(completionErr.Error(), "decision_pending"):
				default:
					t.Fatalf("completion and decision must not both succeed: completion=%v; decision=%v", completionErr, decisionErr)
				}
				return
			}
			err := UpdateDelivery(path, patch, fixtureHash(before))
			if tc.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			after, readErr := os.ReadFile(path)
			if readErr != nil || !bytes.Equal(before, after) || err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("want unmodified record and error containing %q, got %v (read: %v)", tc.wantError, err, readErr)
			}
		})
	}
}

func TestDeliveryStageTransitions(t *testing.T) {
	for _, tc := range []struct {
		name, from, resume, to, proposedResume, wantError string
		tasks                                             []Task
		repoint                                           bool
	}{
		{name: "cannot skip control readiness", from: "preparing_control", to: "developing", wantError: "delivery_transition"},
		{name: "cannot enter a legacy stage", from: "developing", to: "releasing", wantError: "delivery_transition"},
		{name: "cannot start with an unknown stage", from: "init", to: "typo", wantError: "delivery_transition"},
		{name: "normal development", from: "control_ready", to: "developing"},
		{name: "active graph stays fixed", from: "developing", to: "developing", repoint: true, wantError: "cannot change the registered task graph"},
		{name: "suspended graph stays fixed", from: "blocked", resume: "developing", to: "blocked", repoint: true, wantError: "cannot change the registered task graph"},
		{name: "suspension cannot replace graph", from: "developing", to: "blocked", repoint: true, wantError: "cannot change the registered task graph"},
		{name: "cannot swap a ready graph on development entry", from: "control_ready", to: "developing", repoint: true, wantError: "cannot change the registered task graph"},
		{name: "record blocker despite stale design", from: "developing", to: "blocked"},
		{name: "cannot forge resume on entry", from: "developing", to: "blocked", proposedResume: "verifying", wantError: "resume_status"},
		{name: "cannot edit saved target while blocked", from: "blocked", resume: "developing", to: "blocked", proposedResume: "verifying", wantError: "resume_status"},
		{name: "resume stored stage", from: "blocked", resume: "developing", to: "developing"},
		{name: "cannot resume to another stage", from: "blocked", resume: "developing", to: "verifying", proposedResume: "verifying", wantError: "resume_status"},
		{name: "document revision", from: "awaiting_design_review", to: "designing"},
		{name: "missing graph prevents verification", from: "developing", to: "verifying", wantError: "verifying"},
		{name: "pending task prevents verification", from: "developing", to: "verifying", tasks: []Task{{ID: "a", Status: "pending"}}, wantError: "pending"},
		{name: "claimed task prevents verification", from: "developing", to: "verifying", tasks: []Task{{ID: "a", Status: "claimed"}}, wantError: "claimed"},
		{name: "empty graph prevents verification", from: "developing", to: "verifying", tasks: []Task{}, wantError: "non-empty"},
		{name: "cannot swap to a terminal graph", from: "developing", to: "verifying", repoint: true, wantError: "cannot change the registered task graph"},
		{name: "terminal graph permits verification", from: "developing", to: "verifying", tasks: []Task{{ID: "a", Status: "skipped"}}},
		{name: "retired release cannot move to verification", from: "releasing", to: "verifying", tasks: []Task{{ID: "a", Status: "skipped"}}, wantError: "delivery_transition"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "delivery.json")
			record := designFixture(t, dir)
			record["status"], record["resume_status"] = tc.from, tc.resume
			record["history"] = []any{map[string]any{"event": "legacy", "value": json.Number("9007199254740993")}}
			record["control"] = map[string]string{"job": "job.json"}
			if tc.to == "blocked" {
				delete(record, "design_checks")
			}
			if tc.tasks != nil {
				for i := range tc.tasks {
					tc.tasks[i].Repo = dir
				}
				writeJSONFixture(t, filepath.Join(dir, "job.json"), Project{Version: 1, Name: "demo", Tasks: tc.tasks})
			}
			before := writeJSONFixture(t, path, record)
			patch := map[string]any{
				"status": tc.to,
				"history": []any{record["history"].([]any)[0], map[string]string{
					"from": "ignored", "to": "ignored", "at": "ignored", "reason": "Move delivery", "evidence": "fixture",
				}},
			}
			if tc.proposedResume != "" {
				patch["resume_status"] = tc.proposedResume
			}
			if tc.repoint {
				patch["control"] = map[string]string{"job": "other.json"}
				if tc.from == tc.to {
					delete(patch, "history")
				}
			}
			data, err := json.Marshal(patch)
			if err != nil {
				t.Fatal(err)
			}
			err = UpdateDelivery(path, data, fixtureHash(before))
			after, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) || !bytes.Equal(before, after) {
					t.Fatalf("want unmodified record and error containing %q, got %v", tc.wantError, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var saved struct {
				Status, UpdatedAt, ResumeStatus string
				History                         []map[string]json.RawMessage
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(after, &fields); err != nil {
				t.Fatal(err)
			}
			for key, target := range map[string]any{
				"status": &saved.Status, "updated_at": &saved.UpdatedAt, "resume_status": &saved.ResumeStatus, "history": &saved.History,
			} {
				if data, ok := fields[key]; ok {
					if err := json.Unmarshal(data, target); err != nil {
						t.Fatal(err)
					}
				}
			}
			wantResume := ""
			if tc.to == "blocked" {
				wantResume = tc.from
			}
			if saved.Status != tc.to || saved.ResumeStatus != wantResume || len(saved.History) != 2 {
				t.Fatalf("unexpected saved transition: %s", after)
			}
			entry := saved.History[1]
			if _, err := time.Parse(time.RFC3339, saved.UpdatedAt); err != nil ||
				string(entry["at"]) != `"`+saved.UpdatedAt+`"` ||
				string(entry["from"]) != `"`+tc.from+`"` || string(entry["to"]) != `"`+tc.to+`"` ||
				string(saved.History[0]["value"]) != "9007199254740993" {
				t.Fatalf("history not generated from the actual transition: %s", after)
			}
		})
	}
}

func TestDeliveryStageHistoryRejectsReplacementAndSameStageAppend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "delivery.json")
	before := []byte(`{"schema_version":2,"status":"init","history":[{"event":"original","n":9007199254740993}]}`)
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, patch := range []string{
		`{"status":"analyzing_requirement"}`,
		`{"status":"analyzing_requirement","history":[{"event":"original","n":9007199254740992},{"reason":"Advance","evidence":"fixture"}]}`,
		`{"history":[{"event":"original","n":9007199254740993},{"reason":"False transition","evidence":"fixture"}]}`,
		`{"history":null}`,
	} {
		if err := UpdateDelivery(path, []byte(patch), fixtureHash(before)); err == nil || !strings.Contains(err.Error(), "delivery_history") {
			t.Fatalf("patch %s: want history error, got %v", patch, err)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(after, before) {
			t.Fatalf("rejected patch changed file: %s (%v)", after, err)
		}
	}
	if err := UpdateDelivery(path, []byte(`{"history":[{"n":9007199254740993,"event":"original"}],"note":"same stage"}`), fixtureHash(before)); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || strings.Count(string(after), `"original"`) != 1 || !bytes.Contains(after, []byte(`"note": "same stage"`)) {
		t.Fatalf("maintenance did not preserve history: %s (%v)", after, err)
	}
}
