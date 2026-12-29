package delivery_dashboard

import (
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"example.com/agent_delivery_kit/coordctl/internal/delivery_control"
	"example.com/agent_delivery_kit/coordctl/internal/delivery_stage"
)

//go:embed dashboard.html
var layout string

//go:embed dashboard.css
var stylesheet string

//go:embed dashboard.js
var script string

var pages = template.Must(template.New("dashboard").Funcs(template.FuncMap{
	"stageLabel": stageLabel, "stageTone": stageTone, "value": labelOrMissing,
	"evidence": delivery_control.DashboardText,
}).Parse(layout))

// stageLabels translates state identifiers without defining order or transitions.
var stageLabels = map[string]string{
	"init": "已初始化", "analyzing_requirement": "需求分析",
	"awaiting_requirement_review": "等待需求评审", "requirement_confirmed": "需求已确认",
	"designing": "技术方案设计", "awaiting_design_review": "等待方案评审", "design_confirmed": "方案已确认",
	"preparing_repos": "仓库准备中", "repos_ready": "仓库已就绪", "preparing_control": "控制文件准备中",
	"control_ready": "任务图已就绪", "developing": "代码开发", "verifying": "集成验收", "completed": "已结项",
	"blocked": "整体阻塞", "awaiting_confirmation": "等待确认（历史状态）",
	"awaiting_code_review": "等待代码评审（历史状态）", "releasing": "发布中（历史状态）",
}

func stageLabel(stage string) string {
	if label, ok := stageLabels[stage]; ok {
		return label
	}
	return stage
}

func stageTone(stage string) string {
	switch {
	case stage == "blocked":
		return "blocked"
	case stage == "completed":
		return "done"
	case strings.HasPrefix(stage, "awaiting_"):
		return "waiting"
	default:
		return "active"
	}
}

func labelOrMissing(value string) string {
	if value == "" {
		return "未登记"
	}
	return value
}

// overviewRow displays one successfully read record or an isolated read error.
type overviewRow struct {
	ID        string // Route identifier.
	Name      string // Display title.
	Stage     string // Recorded state.
	Updated   string // Recorded update time.
	Issue     string // Read or decision-log error.
	Attention string // Summary of known items needing attention.
	Busy      bool   // Whether the row should be shown before routine work.
}

// option is a filter value and its human-readable label.
type option struct {
	ID    string // Raw filter identifier.
	Label string // Visible label.
}

// overviewPage contains locally aggregated facts for the overview template.
type overviewPage struct {
	Prefix     string        // Session root.
	Token      string        // Source form token.
	Filter     string        // Selected raw state.
	Query      string        // Search text.
	Stages     []option      // State filter options.
	Rows       []overviewRow // Filtered records.
	Issues     []string      // Source discovery and request errors.
	Feedback   string        // Directory import result.
	OpenImport bool          // Whether to show feedback in the import dialog.
	Total      int           // Discovered demands.
	Waiting    int           // Recorded pending reviews.
	Blocked    int           // Overall blockers.
	Done       int           // Closed deliveries.
}

// overview rereads discovered records and never invokes Git.
func (h *handler) overview(w http.ResponseWriter, r *http.Request, code int, formError string) {
	found, issues := h.entries()
	query := r.URL.Query()
	filter := query.Get("stage")
	if filter == "" {
		filter = "open"
	}
	page := overviewPage{Prefix: h.prefix, Token: h.token, Filter: filter, Query: query.Get("q"), Issues: issues,
		Total: len(found), Feedback: formError, OpenImport: formError != ""}
	if added, aerr := strconv.Atoi(query.Get("added")); aerr == nil && added >= 0 {
		if previous, err := strconv.Atoi(query.Get("existing")); err == nil && previous >= 0 {
			page.Feedback = fmt.Sprintf("新增 %d 项，已存在 %d 项。", added, previous)
			if failed, err := strconv.Atoi(query.Get("failed")); err == nil && failed > 0 {
				page.Feedback += fmt.Sprintf("有 %d 项读取失败，原因在列表中单独显示。", failed)
			}
			page.OpenImport = true
		}
	}
	stages := delivery_stage.KnownStages()
	var allRows []overviewRow
	for _, e := range found {
		row := e.overview()
		if stage := row.Stage; stage != "" && !slices.Contains(stages, stage) {
			stages = append(stages, stage)
		}
		switch {
		case row.Stage == "completed":
			page.Done++
		case row.Stage == "blocked":
			page.Blocked++
		case stageTone(row.Stage) == "waiting":
			page.Waiting++
		}
		allRows = append(allRows, row)
	}
	page.Stages = []option{{"open", "未结项需求"}, {"all", "全部状态"}}
	for _, stage := range stages {
		page.Stages = append(page.Stages, option{stage, stageLabel(stage)})
	}
	if filter != "open" && filter != "all" && !slices.Contains(stages, filter) {
		page.Issues = append(page.Issues, "所选状态不存在")
	}
	for _, row := range allRows {
		if (filter == "open" && row.Stage == "completed") || (filter != "all" && filter != "open" && filter != row.Stage) {
			continue
		}
		search := strings.ToLower(row.Name + " " + row.Stage + " " + stageLabel(row.Stage) + " " + row.Attention)
		if !strings.Contains(search, strings.ToLower(strings.TrimSpace(page.Query))) {
			continue
		}
		page.Rows = append(page.Rows, row)
	}
	sort.Slice(page.Rows, func(i, j int) bool { return overviewBefore(page.Rows[i], page.Rows[j]) })
	writePage(w, r, code, "overview", page)
}

func (e entry) overview() overviewRow {
	row := overviewRow{ID: e.ID, Name: filepath.Base(e.Dir)}
	v, err := delivery_control.ReadDashboard(e.Dir, e.read, false)
	if err != nil {
		row.Issue = "交付记录无法读取：" + err.Error()
		row.Busy = true
		return row
	}
	if v.Name != "" {
		row.Name = v.Name
	}
	row.Stage, row.Updated = v.Stage, v.UpdatedAt
	if v.Stage == "blocked" && v.ResumeStage != "" {
		row.Attention = "恢复状态：" + stageLabel(v.ResumeStage)
	}
	fragments := []string{row.Attention}
	if n := len(v.Blockers); n > 0 {
		fragments = append(fragments, fmt.Sprintf("%d 项未解除阻塞", n))
	}
	if n := len(v.PendingDocuments); n > 0 {
		fragments = append(fragments, fmt.Sprintf("%d 份文档待处理", n))
	}
	if n := len(v.PendingDecisions); n > 0 {
		fragments = append(fragments, fmt.Sprintf("%d 项决策待确认", n))
	}
	row.Attention = strings.Join(slices.DeleteFunc(fragments, func(s string) bool { return s == "" }), "；")
	row.Issue = strings.Join(v.Notices, "；")
	row.Busy = row.Stage != "completed" && (row.Attention != "" || row.Issue != "" || row.Stage == "blocked" || stageTone(row.Stage) == "waiting")
	return row
}

func overviewBefore(a, b overviewRow) bool {
	if (a.Stage == "completed") != (b.Stage == "completed") {
		return b.Stage == "completed"
	}
	if a.Busy != b.Busy {
		return a.Busy
	}
	at, _ := time.Parse(time.RFC3339, a.Updated)
	bt, _ := time.Parse(time.RFC3339, b.Updated)
	if !at.Equal(bt) {
		return at.After(bt)
	}
	if a.Name != b.Name {
		return a.Name < b.Name
	}
	return a.ID < b.ID
}

// timelineNode identifies a recorded event or the separately recorded current state.
type timelineNode struct {
	delivery_control.DashboardEvent
	Current bool   // Current actual status marker.
	Link    string // Selects this event while retaining the expanded list.
}

// detailPage contains a single delivery snapshot and the requested event detail.
type detailPage struct {
	Prefix     string                              // Session root.
	ID         string                              // Route identifier.
	Name       string                              // Display title.
	Record     delivery_control.DashboardRecord    // Current delivery view.
	Nodes      []timelineNode                      // Visible events, oldest recorded first.
	FlowCount  int                                 // Number of recorded transitions.
	FlowLimit  int                                 // Current visible limit.
	OlderLink  string                              // Next older batch, if any.
	CloseLink  string                              // Returns to the selected row without closing the list.
	Selected   timelineNode                        // Current selection, if any.
	Kind       string                              // Which material to show.
	Preview    documentPreview                     // Optional document preview.
	Material   template.HTML                       // Directory-scoped supporting material.
	Versions   []delivery_control.DashboardVersion // Recorded review history for the selected document.
	Resume     string                              // Stage affected by the selected block.
	Error      string                              // Isolated record or node diagnostic.
	FinalRound string                              // Unique final round identifier, if registered.
}

// detail resolves a route to an existing delivery and never accepts a filesystem path.
func (h *handler) detail(w http.ResponseWriter, r *http.Request, id string) {
	entries, _ := h.entries()
	e, ok := entries[id]
	if !ok {
		http.NotFound(w, r)
		return
	}
	v, err := delivery_control.ReadDashboard(e.Dir, e.read, true)
	page := detailPage{Prefix: h.prefix, ID: id, Name: filepath.Base(e.Dir), Record: v}
	if err != nil {
		page.Error = "交付记录无法读取：" + err.Error()
		writePage(w, r, http.StatusOK, "detail", page)
		return
	}
	if v.Name != "" {
		page.Name = v.Name
	}
	for _, event := range v.History {
		page.Nodes = append(page.Nodes, timelineNode{DashboardEvent: event})
	}
	if last := len(page.Nodes) - 1; last >= 0 && page.Nodes[last].To == v.Stage {
		page.Nodes[last].Current = true
	} else {
		page.Nodes = append(page.Nodes, timelineNode{DashboardEvent: delivery_control.DashboardEvent{Key: "current", To: v.Stage}, Current: true})
	}
	key := r.URL.Query().Get("node")
	if key != "" {
		i := slices.IndexFunc(page.Nodes, func(node timelineNode) bool { return node.Key == key })
		if i < 0 {
			page.Error = "所选历史节点不可用，流转记录可能已变更。"
		} else {
			page.Selected = page.Nodes[i]
			page.Kind = sectionFor(page.Selected.To)
			switch page.Kind {
			case "sources":
				page.Preview = previewSources(e, v)
			case "requirement", "design":
				page.Preview = previewDocument(e, v, page.Kind, page.Selected)
				if strings.HasPrefix(page.Selected.To, "awaiting_") {
					page.Versions = v.DocumentVersions(page.Kind)
				}
			case "blocked":
				page.Resume = page.Selected.From
				if page.Selected.Current && v.ResumeStage != "" {
					page.Resume = v.ResumeStage
				}
			case "control":
				page.Material = renderMaterial(e, v.Execution)
			case "validation":
				page.Material = renderMaterial(e, v.ValidationPlan)
			case "completion":
				page.Material = renderMaterial(e, v.Completion.ReportPath)
			}
		}
	}
	matches := 0
	for _, round := range v.Rounds {
		if round.ID != "" && round.ID == v.Completion.Round {
			matches++
		}
	}
	if matches == 1 {
		page.FinalRound = v.Completion.Round
	}
	page.prepareFlow(r.URL.Query())
	writePage(w, r, http.StatusOK, "detail", page)
}

const flowBatchSize = 10

// prepareFlow orders and paginates the one visible list without changing event identities.
func (p *detailPage) prepareFlow(query url.Values) {
	p.FlowCount = len(p.Record.History)
	limit := flowBatchSize
	if requested, err := strconv.Atoi(query.Get("limit")); err == nil {
		limit = max(limit, requested)
	}
	// Older bookmarks can target an event in the previously expanded history.
	if query.Get("history") == "1" {
		limit = len(p.Nodes)
	}
	if i := slices.IndexFunc(p.Nodes, func(node timelineNode) bool { return node.Key == p.Selected.Key }); i >= 0 {
		distance := len(p.Nodes) - i
		limit = max(limit, (distance+flowBatchSize-1)/flowBatchSize*flowBatchSize)
	}
	p.FlowLimit = min(limit, len(p.Nodes))
	start := len(p.Nodes) - p.FlowLimit
	if start > 0 {
		next := min(p.FlowLimit+flowBatchSize, len(p.Nodes))
		p.OlderLink = p.flowLink(p.Selected.Key, next, "event-"+p.Nodes[start].Key)
	}
	p.Nodes = p.Nodes[start:]
	for i := range p.Nodes {
		p.Nodes[i].Link = p.flowLink(p.Nodes[i].Key, p.FlowLimit, "preview")
	}
	if p.Selected.Key != "" {
		p.CloseLink = p.flowLink("", p.FlowLimit, "event-"+p.Selected.Key)
	}
}

func (p detailPage) flowLink(key string, limit int, anchor string) string {
	q := url.Values{}
	if key != "" {
		q.Set("node", key)
	}
	if limit > flowBatchSize {
		q.Set("limit", strconv.Itoa(limit))
	}
	return (&url.URL{Path: p.Prefix + "deliveries/" + p.ID, RawQuery: q.Encode(), Fragment: anchor}).String()
}

func sectionFor(stage string) string {
	switch stage {
	case "analyzing_requirement":
		return "sources"
	case "awaiting_requirement_review", "requirement_confirmed":
		return "requirement"
	case "designing", "awaiting_design_review", "design_confirmed":
		return "design"
	case "preparing_repos", "repos_ready":
		return "repositories"
	case "preparing_control", "control_ready":
		return "control"
	case "developing":
		return "tasks"
	case "verifying":
		return "validation"
	case "completed":
		return "completion"
	case "blocked":
		return "blocked"
	default:
		return ""
	}
}

func writePage(w http.ResponseWriter, r *http.Request, code int, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	if r.Method != http.MethodHead {
		_ = pages.ExecuteTemplate(w, name, data)
	}
}

var errUnavailableDocument = errors.New("文档不可用")
