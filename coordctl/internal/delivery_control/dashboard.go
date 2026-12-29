package delivery_control

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"example.com/agent_delivery_kit/coordctl/internal/delivery_stage"
)

// DashboardRecord combines review records and read-only task diagnostics from one snapshot.
type DashboardRecord struct {
	DeliveryStatus
	CreatedAt      string
	UpdatedAt      string                       // Recorded update time.
	Documents      map[string]DashboardDocument // Current document entrances.
	History        []DashboardEvent             // Ordered status transitions.
	Activities     []DashboardActivity          // Facts associated with a stage entry.
	Repositories   []DashboardRepository        // Registered changing repositories.
	Rounds         []DashboardRound             // Registered validation rounds.
	Completion     DashboardCompletion          // Closeout facts.
	Execution      string                       // Recorded execution entry.
	ValidationPlan string                       // Recorded integration plan.
	SourceIndex    string                       // Registered source index.
	Sources        []DashboardSource            // Registered input references.
	Graph          string                       // Graph availability.
	Notices        []string                     // Isolated read or validation failures.
	approvals      []dashboardApproval          // Evidence for historical document selection.
}

// DashboardDocument identifies the current registered document.
type DashboardDocument struct {
	Path               string          `json:"path"`                // Current file.
	Version            string          `json:"version"`             // Current content version.
	OnlineURL          string          `json:"online_url"`          // Registered online entrance.
	ReviewStatus       string          `json:"review_status"`       // Current review state.
	ConfirmedVersion   string          `json:"confirmed_version"`   // Latest registered confirmed version.
	RequirementVersion string          `json:"requirement_version"` // Requirement used as design input.
	Revisions          json.RawMessage `json:"revisions"`           // Historical revision records, where available.
	ReviewCandidate    reviewCandidate `json:"review_candidate"`    // Currently submitted document bytes.
}

// DashboardSource is a recorded input rather than an opened auxiliary file.
type DashboardSource struct {
	Name      string // Source name or identifier.
	Reference string // Recorded origin.
}

// DashboardVersion shows an explicitly recorded revision or whole-document approval.
type DashboardVersion struct {
	Version string // Recorded version.
	At      string // Recorded time, if any.
	Status  string // Recorded review status.
	Change  string // Recorded change summary.
}

// DashboardEvent identifies an actual stage transition.
type DashboardEvent struct {
	Key             string          `json:"id"`               // Stable identity of the selected event.
	From            string          `json:"from"`             // Prior stage.
	To              string          `json:"to"`               // Entered stage.
	At              string          `json:"at"`               // Transition time.
	Reason          string          `json:"reason"`           // Recorded trigger.
	Evidence        json.RawMessage `json:"evidence"`         // Evidence in its original JSON shape.
	ApprovalID      string          `json:"approval_id"`      // Optional direct approval reference.
	ReviewCandidate reviewCandidate `json:"review_candidate"` // Submission bound at the review transition.
}

// DashboardRepository shows a repository and its registered baseline.
type DashboardRepository struct {
	Name       string   // Repository name.
	Milestones []string // Milestone identifiers explicitly present in the repository record.
	Branch     string   // Delivery branch.
	BaseRef    string   // Baseline reference.
	BaseCommit string   // Pinned baseline commit.
	PreparedAt string   // Recorded preparation time.
}

// DashboardRound shows a registered validation round.
type DashboardRound struct {
	ID     string          `json:"id"`     // Round identifier.
	At     string          `json:"at"`     // Recorded time.
	Scope  json.RawMessage `json:"scope"`  // Scope in its recorded shape.
	Result string          `json:"result"` // Recorded outcome.
}

// DashboardCompletion shows closeout facts without granting access to the report.
type DashboardCompletion struct {
	At         string // Recorded closeout timestamp.
	Basis      string // Recorded basis.
	Evidence   string // Summary evidence.
	Round      string // Explicitly selected final round.
	Report     bool   // Whether a report is registered.
	ReportPath string // Registered report entrance, for directory-scoped preview only.
}

type dashboardApproval struct {
	approvalRecord
	Snapshot string `json:"document_snapshot"` // Historical document path.
	Digest   string `json:"content_sha256"`    // Confirmed document digest.
}

// DashboardApproval identifies bytes that may be labeled as a historical confirmed draft.
type DashboardApproval struct {
	Snapshot           string // Historical document path, if recorded.
	Digest             string // Expected byte-level SHA-256.
	Version            string // Confirmed document version.
	At                 string // Confirmation time.
	RequirementVersion string // Requirement version approved as part of a design.
}

// ReadDashboard reads a dashboard view using only the caller's directory-scoped reader.
func ReadDashboard(dir string, read func(string) ([]byte, error), detail bool) (DashboardRecord, error) {
	data, err := read("delivery.json")
	if err != nil {
		return DashboardRecord{}, err
	}
	var record deliveryRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return DashboardRecord{}, err
	}
	if record.Status == "" || record.Version < 0 || record.Version > 1 {
		return DashboardRecord{}, errors.New("交付记录缺少状态或版本不受支持")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return DashboardRecord{}, err
	}
	view := DashboardRecord{DeliveryStatus: record.statusOverview(), CreatedAt: jsonString(fields["created_at"]), UpdatedAt: jsonString(fields["updated_at"])}
	if err := view.readDashboardFacts(fields); err != nil {
		return DashboardRecord{}, err
	}
	graph, required := locateProject(filepath.Join(dir, "delivery.json"), "", record)
	view.readDecisions(record, graph, read)
	if detail {
		view.readDetails(record, fields)
		view.readGraph(record, graph, required, read)
	}
	return view, nil
}

func (v *DashboardRecord) readDecisions(record deliveryRecord, graph string, read func(string) ([]byte, error)) {
	log := filepath.Join(filepath.Dir(graph), "decisions.jsonl")
	data, err := read(log)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err == nil {
		var decisions []Decision
		decisions, err = parseDecisionLog(log, data)
		if err == nil {
			v.PendingDecisions = record.pendingDecisions(decisions)
			return
		}
	}
	v.Notices = append(v.Notices, "待确认决策无法读取："+err.Error())
}

func (v *DashboardRecord) readDetails(record deliveryRecord, fields map[string]json.RawMessage) {
	decodeField(fields["documents"], &v.Documents)
	v.Execution = jsonString(object(fields["control"])["execution"])
	v.SourceIndex = first(jsonString(fields["source_index"]), jsonString(object(fields["source_index"])["path"]))
	for _, raw := range array(fields["sources"]) {
		source := object(raw)
		name := first(jsonString(source["title"]), jsonString(source["name"]), jsonString(source["id"]))
		ref := first(jsonString(source["url"]), jsonString(source["origin"]), jsonString(source["source"]), jsonString(source["path"]), jsonString(raw))
		if name != "" || ref != "" {
			v.Sources = append(v.Sources, DashboardSource{Name: name, Reference: ref})
		}
	}
	for _, raw := range array(fields["approvals"]) {
		var a dashboardApproval
		if json.Unmarshal(raw, &a) == nil {
			v.approvals = append(v.approvals, a)
		}
	}
	repositories := array(fields["repositories"])
	for i, repo := range record.Repositories {
		if !repo.carriesDeliveryChanges() || i >= len(repositories) {
			continue
		}
		repoFields := object(repositories[i])
		v.Repositories = append(v.Repositories, DashboardRepository{
			Name:       first(repo.Alias, jsonString(repoFields["id"]), repo.Repo),
			Milestones: recordedMilestones(repoFields),
			Branch:     repo.Branch, BaseCommit: first(repo.BaseCommit, repo.BaselineCommit),
			BaseRef: first(jsonString(repoFields["base_ref"]), jsonString(repoFields["baseline_ref"])), PreparedAt: jsonString(repoFields["prepared_at"]),
		})
	}
	validation := object(fields["integration_validation"])
	v.ValidationPlan = jsonString(validation["plan"])
	for _, raw := range array(validation["rounds"]) {
		var round DashboardRound
		if json.Unmarshal(raw, &round) == nil && (round.ID != "" || round.At != "" || round.Result != "" || len(round.Scope) > 0) {
			v.Rounds = append(v.Rounds, round)
		}
	}
	c := object(fields["completion"])
	v.Completion = DashboardCompletion{At: jsonString(fields["completed_at"]), Basis: jsonString(c["basis"]),
		Evidence: jsonString(c["evidence"]), Round: jsonString(c["validation_round"]),
		Report: jsonString(fields["report"]) != "", ReportPath: jsonString(fields["report"])}
}

func recordedMilestones(fields map[string]json.RawMessage) []string {
	var ids []string
	if current := jsonString(fields["current_milestone"]); current != "" {
		ids = append(ids, current)
	}
	for key, raw := range fields {
		prefix, suffix, ok := strings.Cut(key, "_")
		if ok && strings.HasPrefix(prefix, "m") && (suffix == "review" || suffix == "status") && jsonString(raw) != "" {
			ids = append(ids, strings.ToUpper(prefix))
		}
	}
	return ids
}

// DocumentVersions returns the registered version changes and approval facts for one document.
func (v DashboardRecord) DocumentVersions(kind string) []DashboardVersion {
	var versions []DashboardVersion
	for _, raw := range array(v.Documents[kind].Revisions) {
		rev := object(raw)
		if id := jsonString(rev["version"]); id != "" {
			versions = append(versions, DashboardVersion{id, first(jsonString(rev["at"]), jsonString(rev["prepared_at"])),
				jsonString(rev["review_status"]), DashboardText(rev["change"])})
		}
	}
	for _, entry := range v.approvals {
		a := entry.approvalRecord
		if a.SupersededAt != "" || a.SupersededBy != "" || a.Status == "superseded" {
			a.SupersededAt, a.SupersededBy = "", ""
			if a.Status == "superseded" {
				a.Status = ""
			}
		}
		if a.Version != "" && a.wholeStageApproval(kind) {
			versions = append(versions, DashboardVersion{a.Version, a.At, "已确认", ""})
		}
	}
	return slices.Compact(versions)
}

func (v *DashboardRecord) readDashboardFacts(fields map[string]json.RawMessage) error {
	if string(fields["dashboard_format"]) != "2" {
		return errors.New("不支持的看板记录格式（需要 dashboard_format 2）")
	}
	created, createErr := time.Parse(time.RFC3339Nano, v.CreatedAt)
	updated, updateErr := time.Parse(time.RFC3339Nano, v.UpdatedAt)
	if createErr != nil || updateErr != nil || updated.Before(created) {
		return errors.New("创建时间或最近更新时间无效")
	}
	stages := delivery_stage.KnownStages()
	if json.Unmarshal(fields["history"], &v.History) != nil || len(v.History) == 0 {
		return errors.New("缺少阶段历史")
	}
	previousStage := ""
	previousAt := created
	entryTimes := make(map[string]time.Time, len(v.History))
	for i, event := range v.History {
		at, err := time.Parse(time.RFC3339Nano, event.At)
		if event.Key != fmt.Sprintf("s%d", i) || event.From != previousStage || event.From == event.To ||
			!slices.Contains(stages, event.To) || err != nil || at.Before(previousAt) || at.After(updated) ||
			(i == 0 && (event.To != "init" || !at.Equal(created))) {
			return fmt.Errorf("阶段历史第 %d 项不连续或无效", i+1)
		}
		previousStage, previousAt = event.To, at
		entryTimes[event.Key] = at
	}
	if previousStage != v.Stage {
		return errors.New("当前状态与最近阶段历史不一致")
	}
	if json.Unmarshal(fields["activities"], &v.Activities) != nil || v.Activities == nil {
		return errors.New("活动记录无效")
	}
	ids := make(map[string]bool, len(v.Activities))
	for _, a := range v.Activities {
		start, ok := entryTimes[a.StageEntryID]
		at, err := time.Parse(time.RFC3339Nano, a.At)
		if !ok || err != nil || at.Before(start) || at.After(updated) || ids[a.ID] ||
			a.ID == "" || a.Kind == "" || a.Summary == "" || !hasEvidence(a.Evidence) {
			return fmt.Errorf("活动记录 %q 无效", a.ID)
		}
		ids[a.ID] = true
	}
	return nil
}

func (v *DashboardRecord) readGraph(record deliveryRecord, path string, required bool, read func(string) ([]byte, error)) {
	data, err := read(path)
	if errors.Is(err, fs.ErrNotExist) && !required {
		v.Graph = "尚未登记任务图"
		return
	}
	var project Project
	if err == nil {
		err = json.Unmarshal(data, &project)
	}
	if err != nil {
		v.Graph = "任务图不可用"
		v.Notices = append(v.Notices, v.Graph+"："+err.Error())
		return
	}
	v.Job = path
	v.GraphIssues = checkGraph(record.Name, &project)
	if len(v.GraphIssues) > 0 {
		v.Graph = "任务图检查失败"
	} else {
		v.Graph = "任务图已读取"
	}
	states := make(map[string]string, len(project.Tasks))
	for _, task := range project.Tasks {
		states[task.ID] = task.Status
	}
	for _, task := range project.Tasks {
		item := taskStatus{ID: task.ID, State: task.Status, Owner: task.Owner, Worktree: task.Repo, DependsOn: task.DependsOn}
		if task.Status == "pending" || task.Status == "claimed" {
			item.BlockedBy = v.recordedTaskIssues(record, task, states)
		}
		v.Tasks = append(v.Tasks, item)
	}
}

func (v DashboardRecord) recordedTaskIssues(record deliveryRecord, task Task, states map[string]string) []statusIssue {
	issues := record.taskBlockerIssues(task.ID)
	if !delivery_stage.AllowsTaskWrites(v.Stage) {
		issues = append(issues, statusIssue{"delivery_stage", "当前整体状态不允许执行任务：" + v.Stage})
	}
	for _, dep := range task.DependsOn {
		if states[dep] != "completed" && states[dep] != "skipped" {
			issues = append(issues, statusIssue{"dependency_incomplete", "等待前置任务：" + dep})
		}
	}
	for _, decision := range v.PendingDecisions {
		if decision.TaskID == task.ID || slices.Contains(task.DependsOn, decision.TaskID) {
			issues = append(issues, statusIssue{"decision_pending", "等待决策确认：" + decision.ID})
		}
	}
	return issues
}

// HistoricalApproval finds a unique, scoped approval for this document confirmation event.
func (v DashboardRecord) HistoricalApproval(kind, key string) (DashboardApproval, bool) {
	i := slices.IndexFunc(v.History, func(event DashboardEvent) bool { return event.Key == key })
	if i < 0 || v.History[i].To != kind+"_confirmed" {
		return DashboardApproval{}, false
	}
	event := v.History[i]
	if event.ApprovalID == "" {
		return DashboardApproval{}, false
	}
	end, err := time.Parse(time.RFC3339, event.At)
	if err != nil {
		return DashboardApproval{}, false
	}
	var found []dashboardApproval
	ids := 0
	for _, a := range v.approvals {
		if event.ApprovalID != "" && event.ApprovalID == a.ID {
			ids++
		}
		if matchesHistoricalApproval(a, kind, event.ApprovalID, end) {
			found = append(found, a)
		}
	}
	if len(found) != 1 || (event.ApprovalID != "" && ids != 1) {
		return DashboardApproval{}, false
	}
	a := found[0]
	return DashboardApproval{a.Snapshot, a.Digest, a.Version, a.At, a.RequirementVersion}, true
}

func matchesHistoricalApproval(a dashboardApproval, kind, id string, end time.Time) bool {
	at, err := time.Parse(time.RFC3339, a.At)
	if err != nil || at.After(end) || a.Version == "" {
		return false
	}
	if a.ID != id {
		return false
	}
	validity := a.approvalRecord
	if validity.SupersededAt != "" || validity.SupersededBy != "" || validity.Status == "superseded" {
		superseded, err := time.Parse(time.RFC3339, validity.SupersededAt)
		if err != nil || !superseded.After(end) {
			return false
		}
		validity.SupersededAt, validity.SupersededBy = "", ""
		if validity.Status == "superseded" {
			validity.Status = ""
		}
	}
	return validity.wholeStageApproval(kind)
}

// DashboardText renders text evidence or JSON without interpreting markup.
func DashboardText(raw json.RawMessage) string {
	if value := jsonString(raw); value != "" {
		return value
	}
	s := strings.TrimSpace(string(raw))
	if s == "null" || s == `""` {
		return ""
	}
	return s
}

func decodeField(raw json.RawMessage, out any) { _ = json.Unmarshal(raw, out) }
func jsonString(raw json.RawMessage) (value string) {
	decodeField(raw, &value)
	return value
}
func object(raw json.RawMessage) (value map[string]json.RawMessage) {
	decodeField(raw, &value)
	return value
}
func array(raw json.RawMessage) (value []json.RawMessage) {
	decodeField(raw, &value)
	return value
}
func first(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
