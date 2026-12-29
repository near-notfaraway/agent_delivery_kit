package delivery_dashboard

import (
	"crypto/sha256"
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
	"evidence": delivery_control.DashboardText, "materialTitle": materialTitle, "beijing": beijingTime,
	"beijingMinute": beijingMinute,
	"taskLabel":     taskLabel, "taskTone": taskTone,
}).Parse(layout))

var beijing = time.FixedZone("UTC+8", 8*60*60)

func beijingTime(raw string) string {
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.In(beijing).Format("2006-01-02 15:04:05") + "（北京时间）"
	}
	return "时间未登记或无法解析"
}

func beijingMinute(raw string) string {
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.In(beijing).Format("2006-01-02 15:04")
	}
	return "时间未登记"
}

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

func isWaitingStage(stage string) bool {
	switch stage {
	case "awaiting_requirement_review", "awaiting_design_review", "awaiting_confirmation", "awaiting_code_review":
		return true
	default:
		return false
	}
}

func stageTone(stage string) string {
	if isWaitingStage(stage) {
		return "waiting"
	}
	switch stage {
	case "blocked":
		return "blocked"
	case "completed":
		return "done"
	case "requirement_confirmed", "design_confirmed", "repos_ready", "control_ready":
		return "ready"
	case "analyzing_requirement", "designing":
		return "planning"
	case "preparing_repos", "preparing_control":
		return "preparing"
	case "developing":
		return "active"
	case "verifying", "releasing":
		return "validation"
	default:
		return "neutral"
	}
}

func taskLabel(state string) string {
	switch state {
	case "pending":
		return "待开始"
	case "claimed":
		return "开发中"
	case "completed":
		return "已完成"
	case "skipped":
		return "已跳过"
	default:
		return labelOrMissing(state)
	}
}

func taskTone(state string) string {
	switch state {
	case "completed":
		return "done"
	case "claimed":
		return "active"
	default:
		return "neutral"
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
	Link      string
	Name      string // Display title.
	Stage     string // Recorded state.
	Created   string
	Updated   string // Recorded update time.
	Invalid   bool
	Issue     string // Read or decision-log error.
	Attention string // Summary of known items needing attention.
	Busy      bool   // Whether the row should be shown before routine work.
	Todos     []detailLink
}

// option is a filter value and its human-readable label.
type option struct {
	ID       string // Raw filter identifier.
	Label    string // Visible label.
	Selected bool
}

type detailLink struct{ Key, Label, URL string }
type metric struct {
	ID, Label, Tone, URL string
	Count                int
	Active               bool
}

const (
	allMetric = iota
	waitingMetric
	blockedMetric
	completedMetric
)

func stageMetric(stage string) int {
	if isWaitingStage(stage) {
		return waitingMetric
	}
	switch stage {
	case "blocked":
		return blockedMetric
	case "completed":
		return completedMetric
	default:
		return allMetric
	}
}

type overviewQuery struct {
	Text, Sort, Direction string
	Stages                []string
	Page                  uint64
	Invalid               bool
}

const overviewPageSize = 10

func parseOverviewQuery(values url.Values) overviewQuery {
	q := overviewQuery{Text: strings.TrimSpace(values.Get("q")), Sort: values.Get("sort"), Direction: values.Get("dir")}
	q.Page, _ = strconv.ParseUint(values.Get("page"), 10, 64)
	q.Page = max(1, q.Page)
	known := delivery_stage.KnownStages()
	for _, stage := range values["stage"] {
		if !slices.Contains(known, stage) {
			q.Invalid = true
		} else if !slices.Contains(q.Stages, stage) {
			q.Stages = append(q.Stages, stage)
		}
	}
	slices.Sort(q.Stages)
	if q.Sort != "created" && q.Sort != "updated" && q.Sort != "priority" {
		q.Sort = "updated"
	}
	if q.Direction != "asc" || q.Sort == "priority" {
		q.Direction = "desc"
	}
	return q
}

func (q overviewQuery) values() url.Values {
	v := url.Values{}
	if q.Text != "" {
		v.Set("q", q.Text)
	}
	if q.Sort != "updated" || q.Direction != "desc" {
		v.Set("sort", q.Sort)
		v.Set("dir", q.Direction)
	}
	for _, stage := range q.Stages {
		v.Add("stage", stage)
	}
	if q.Page > 1 {
		v.Set("page", strconv.FormatUint(q.Page, 10))
	}
	return v
}

func localURL(path string, query url.Values, fragment string) string {
	return (&url.URL{Path: path, RawQuery: query.Encode(), Fragment: fragment}).String()
}

func (q overviewQuery) sortURL(prefix, field string) string {
	if q.Sort == field && q.Direction == "desc" {
		q.Direction = "asc"
	} else {
		q.Direction = "desc"
	}
	q.Sort = field
	q.Page = 1
	return localURL(prefix, q.values(), "")
}

// overviewPage contains locally aggregated facts for the overview template.
type overviewPage struct {
	Prefix                             string // Session root.
	Token                              string // Source form token.
	CanImport                          bool   // Whether this response can offer source registration.
	CanPickDirectory                   bool   // Whether native directory selection is available.
	Query                              overviewQuery
	Stages                             []option // State filter options.
	CreatedSort, UpdatedSort, ClearURL string
	Rows                               []overviewRow // Filtered records.
	Issues                             []string      // Source discovery and request errors.
	Feedback                           string        // Directory import result.
	OpenImport                         bool          // Whether to show feedback in the import dialog.
	Metrics                            []metric
	First, Last, Total                 int
	PageCount                          uint64
	PreviousURL, NextURL, SortLabel    string
}

// overview rereads discovered records and never invokes Git.
func (h *handler) overview(w http.ResponseWriter, r *http.Request, code int, formError string) {
	found, issues := h.entries()
	query := r.URL.Query()
	q := parseOverviewQuery(query)
	if r.Method != http.MethodGet {
		q.Page = 1 // Import feedback renders the first page.
	}
	page := overviewPage{Prefix: h.prefix, Token: h.token, CanImport: canImportSources(r), CanPickDirectory: h.directoryPicker != nil, Query: q, Issues: issues, Feedback: formError, OpenImport: formError != "",
		CreatedSort: q.sortURL(h.prefix, "created"), UpdatedSort: q.sortURL(h.prefix, "updated")}
	page.SortLabel = "待处理优先"
	if q.Sort != "priority" {
		page.SortLabel = "最近更新"
		if q.Sort == "created" {
			page.SortLabel = "创建时间"
		}
		if q.Direction == "asc" {
			page.SortLabel += "：升序"
		} else {
			page.SortLabel += "：降序"
		}
	}
	var stagesByMetric [4][]string
	for _, stage := range delivery_stage.KnownStages() {
		page.Stages = append(page.Stages, option{stage, stageLabel(stage), slices.Contains(q.Stages, stage)})
		group := stageMetric(stage)
		if group != allMetric {
			stagesByMetric[group] = append(stagesByMetric[group], stage)
		}
	}
	for group, item := range [...]struct {
		id, label, tone string
	}{
		allMetric:       {"all", "全部需求", ""},
		waitingMetric:   {"waiting", "待确认或评审", "waiting"},
		blockedMetric:   {"blocked", "阻塞中需求", "blocked"},
		completedMetric: {"completed", "已结项需求", "done"},
	} {
		target := q
		target.Page = 1
		target.Stages = stagesByMetric[group]
		page.Metrics = append(page.Metrics, metric{ID: item.id, Label: item.label, Tone: item.tone,
			URL: localURL(h.prefix, target.values(), ""), Active: !q.Invalid && slices.Equal(q.Stages, target.Stages)})
	}
	clear := q
	clear.Page = 1
	clear.Stages = nil
	page.ClearURL = localURL(h.prefix, clear.values(), "")
	if q.Invalid {
		page.Issues = append(page.Issues, "所选状态不存在；请清除或重新选择状态条件。")
	}
	if added, aerr := strconv.Atoi(query.Get("added")); aerr == nil && added >= 0 {
		if previous, err := strconv.Atoi(query.Get("existing")); err == nil && previous >= 0 {
			page.Feedback = fmt.Sprintf("新增 %d 项，已存在 %d 项。", added, previous)
			if failed, err := strconv.Atoi(query.Get("failed")); err == nil && failed > 0 {
				page.Feedback += fmt.Sprintf("有 %d 项读取失败，原因在列表中单独显示。", failed)
			}
			page.OpenImport = true
		}
	}
	needle := strings.ToLower(q.Text)
	for _, e := range found {
		row := e.overview(h.prefix, q)
		if row.Invalid {
			page.Issues = append(page.Issues, row.Name+"："+row.Issue)
			continue
		}
		search := []string{row.Name, row.Stage, stageLabel(row.Stage), row.Attention}
		for _, todo := range row.Todos {
			search = append(search, todo.Label, todo.Key)
		}
		if !strings.Contains(strings.ToLower(strings.Join(search, " ")), needle) {
			continue
		}
		page.Metrics[allMetric].Count++
		if group := stageMetric(row.Stage); group != allMetric {
			page.Metrics[group].Count++
		}
		if q.Invalid || (len(q.Stages) != 0 && !slices.Contains(q.Stages, row.Stage)) {
			continue
		}
		page.Rows = append(page.Rows, row)
	}
	slices.Sort(page.Issues)
	sort.Slice(page.Rows, func(i, j int) bool { return overviewBefore(page.Rows[i], page.Rows[j], q) })
	page.Total = len(page.Rows)
	lastPage := uint64(max(1, (page.Total+overviewPageSize-1)/overviewPageSize))
	page.PageCount = lastPage
	if r.Method == http.MethodGet && query.Has("page") {
		canonicalPage := min(q.Page, lastPage)
		requested := query.Get("page")
		if canonicalPage == 1 {
			query.Del("page")
		} else {
			query.Set("page", strconv.FormatUint(canonicalPage, 10))
		}
		if canonicalPage == 1 || query.Get("page") != requested {
			http.Redirect(w, r, localURL(h.prefix, query, ""), http.StatusFound)
			return
		}
	}
	if page.Total > 0 {
		start := (int(q.Page) - 1) * overviewPageSize
		page.First, page.Last = start+1, min(start+overviewPageSize, page.Total)
		page.Rows = page.Rows[start:page.Last]
	}
	if q.Page > 1 {
		previous := q
		previous.Page--
		page.PreviousURL = localURL(h.prefix, previous.values(), "results-scroll")
	}
	if q.Page < lastPage {
		next := q
		next.Page++
		page.NextURL = localURL(h.prefix, next.values(), "results-scroll")
	}
	writePage(w, r, code, "overview", page)
}

func (e entry) overview(prefix string, q overviewQuery) overviewRow {
	row := overviewRow{ID: e.ID, Name: filepath.Base(e.Dir)}
	v, err := delivery_control.ReadDashboard(e.Dir, e.read, false)
	if err != nil {
		row.Issue = "交付记录无法读取：" + err.Error()
		row.Invalid = true
		return row
	}
	if v.Name != "" {
		row.Name = v.Name
	}
	row.Stage, row.Created, row.Updated = v.Stage, v.CreatedAt, v.UpdatedAt
	path := prefix + "deliveries/" + e.ID
	row.Link = localURL(path, q.values(), "")
	if v.Stage == "blocked" && v.ResumeStage != "" {
		row.Attention = "恢复状态：" + stageLabel(v.ResumeStage)
	}
	fragments := []string{row.Attention}
	if n := len(v.Blockers); n > 0 {
		fragments = append(fragments, fmt.Sprintf("%d 项未解除阻塞", n))
		row.Todos = append(row.Todos, detailLink{Label: "处理阻塞", URL: localURL(path, q.values(), "delivery-blocker")})
	} else if v.Stage == "blocked" {
		row.Todos = append(row.Todos, detailLink{Label: "查看阻塞", URL: localURL(path, q.values(), "delivery-blocked")})
	}
	if n := len(v.PendingDocuments); n > 0 {
		fragments = append(fragments, fmt.Sprintf("%d 份文档待处理", n))
		for _, doc := range v.PendingDocuments {
			params := q.values()
			key := "material"
			action := "处理"
			if doc.ReviewStatus == "awaiting_review" || doc.ReviewStatus == "awaiting_confirmation" {
				key = "review"
				action = "评审"
				if doc.ReviewStatus == "awaiting_confirmation" {
					action = "确认"
				}
			}
			params.Set(key, doc.Kind)
			row.Todos = append(row.Todos, detailLink{Label: action + materialTitle(doc.Kind), URL: localURL(path, params, "preview")})
		}
	}
	if n := len(v.PendingDecisions); n > 0 {
		fragments = append(fragments, fmt.Sprintf("%d 项决策待确认", n))
		for i, decision := range v.PendingDecisions {
			label := "确认决策"
			if n > 1 {
				label += fmt.Sprintf(" %d", i+1)
			}
			row.Todos = append(row.Todos, detailLink{Key: decision.ID, Label: label, URL: localURL(path, q.values(), decisionAnchor(decision.ID))})
		}
	}
	row.Attention = strings.Join(slices.DeleteFunc(fragments, func(s string) bool { return s == "" }), "；")
	row.Issue = strings.Join(v.Notices, "；")
	if row.Issue != "" {
		row.Todos = append(row.Todos, detailLink{Label: "查看记录提示", URL: localURL(path, q.values(), "delivery-notice")})
	}
	row.Busy = row.Stage != "completed" && (row.Attention != "" || row.Issue != "" || row.Stage == "blocked" || stageTone(row.Stage) == "waiting")
	return row
}

func overviewBefore(a, b overviewRow, q overviewQuery) bool {
	if q.Sort == "priority" {
		if (a.Stage == "completed") != (b.Stage == "completed") {
			return b.Stage == "completed"
		}
		if a.Busy != b.Busy {
			return a.Busy
		}
	}
	x, y := a.Updated, b.Updated
	if q.Sort == "created" {
		x, y = a.Created, b.Created
	}
	at, _ := time.Parse(time.RFC3339Nano, x)
	bt, _ := time.Parse(time.RFC3339Nano, y)
	if !at.Equal(bt) {
		if q.Sort != "priority" && q.Direction == "asc" {
			return at.Before(bt)
		}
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
	Current    bool   // Current actual status marker.
	Link       string // Selects this event while retaining the expanded list.
	Activities []activityView
}

// detailPage contains a single delivery snapshot and the requested event detail.
type detailPage struct {
	Prefix                                        string                              // Session root.
	ID                                            string                              // Route identifier.
	Name                                          string                              // Display title.
	Record                                        delivery_control.DashboardRecord    // Current delivery view.
	Nodes                                         []timelineNode                      // Visible events, oldest recorded first.
	FlowCount                                     int                                 // Number of recorded transitions.
	FlowLimit                                     int                                 // Current visible limit.
	OlderLink                                     string                              // Next older batch, if any.
	CloseLink                                     string                              // Returns to the selected row without closing the list.
	Selected                                      timelineNode                        // Current selection, if any.
	Kind                                          string                              // Which material to show.
	Preview                                       documentPreview                     // Selected document.
	Versions                                      []delivery_control.DashboardVersion // Recorded review history for the selected document.
	Resume                                        string                              // Stage affected by the selected block.
	Released                                      delivery_control.DashboardEvent     // Recorded transition out of the block.
	Resuming                                      bool
	Error                                         string // Isolated record or node diagnostic.
	FinalRound                                    string // Unique final round identifier, if registered.
	Query                                         overviewQuery
	BackLink, ReaderLink, ReaderBack, CurrentLink string
	ReaderLabel, CurrentLabel                     string
	Materials                                     []detailLink
	ReviewGroups                                  []reviewRepository
	AllDevelopmentLink                            string
	DevelopmentCount, AllDevelopmentCount         string
	ReviewFile                                    string
	Decisions                                     []decisionLink
	MaterialKey                                   string
	Reading                                       bool
}

type decisionLink struct{ Anchor, ID, Problem string }

func decisionAnchor(id string) string {
	return fmt.Sprintf("decision-%x", sha256.Sum256([]byte(id)))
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
	query := r.URL.Query()
	q := parseOverviewQuery(query)
	page := detailPage{Prefix: h.prefix, ID: id, Name: filepath.Base(e.Dir), Record: v, Query: q,
		BackLink: localURL(h.prefix, q.values(), "row-"+id)}
	if err != nil {
		page.Error = "交付记录无法读取：" + err.Error()
		writePage(w, r, http.StatusOK, "detail", page)
		return
	}
	if v.Name != "" {
		page.Name = v.Name
	}
	activities := make(map[string][]activityView)
	for _, a := range v.Activities {
		activities[a.StageEntryID] = append(activities[a.StageEntryID], activityDetails(a))
	}
	for i, event := range v.History {
		page.Nodes = append(page.Nodes, timelineNode{DashboardEvent: event, Activities: activities[event.Key], Current: i == len(v.History)-1})
	}
	for _, material := range []string{"tasks", "requirement", "design", "validation"} {
		label := materialTitle(material)
		if material == "tasks" {
			label = "开发资料"
		}
		page.Materials = append(page.Materials, detailLink{material, label, page.documentLink("", material, false, 0, "preview")})
	}
	for _, d := range v.PendingDecisions {
		page.Decisions = append(page.Decisions, decisionLink{decisionAnchor(d.ID), d.ID, d.Problem})
	}
	key := query.Get("node")
	if key != "" {
		i := slices.IndexFunc(page.Nodes, func(node timelineNode) bool { return node.Key == key })
		if i < 0 {
			page.Error = "所选历史节点不可用，流转记录可能已变更。"
		} else {
			page.Selected = page.Nodes[i]
			page.Resuming = page.Selected.From == "blocked"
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
				if i+1 < len(page.Nodes) && page.Nodes[i+1].From == "blocked" {
					page.Released = page.Nodes[i+1].DashboardEvent
				}
			case "control":
				page.Preview = previewMaterial(e, materialTitle(page.Kind), v.Execution)
			case "validation":
				page.Preview = previewMaterial(e, materialTitle(page.Kind), v.ValidationPlan)
			case "completion":
				page.Preview = previewMaterial(e, materialTitle(page.Kind), v.Completion.ReportPath)
			}
		}
	} else if review := query.Get("review"); review == "requirement" || review == "design" {
		page.Preview = previewReviewCandidate(e, v.Documents[review], review)
		page.MaterialKey, page.Kind = "review-"+review, review
	} else if material := query.Get("material"); material != "" {
		switch material {
		case "requirement", "design":
			page.Preview = previewDocument(e, v, material, timelineNode{})
		case "validation":
			page.Preview = previewMaterial(e, materialTitle(material), v.ValidationPlan)
		case "tasks":
		default:
			page.Error = "所选资料不可用。"
		}
		if page.Error == "" {
			page.MaterialKey, page.Kind = material, material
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
	page.prepareFlow(query)
	if page.Kind == "tasks" {
		page.ReviewGroups = reviewGroups(v, page.Selected.Key)
		if page.Selected.Key != "" {
			page.AllDevelopmentLink = page.documentLink("", "tasks", false, page.FlowLimit, "preview")
		}
		if requested := query.Get("review_item"); query.Get("mode") == "read" && requested != "" {
			if page.readMilestone(w, r, e, requested) {
				return
			}
			page.Error = "所选里程碑评审不属于此处。"
		}
		page.DevelopmentCount = developmentCount(page.ReviewGroups)
		if page.AllDevelopmentLink != "" {
			page.AllDevelopmentCount = developmentCount(reviewGroups(v, ""))
		}
		for _, group := range page.ReviewGroups {
			for _, milestone := range group.Milestones {
				for _, review := range milestone.Rounds {
					if body := review.read(e); len(body) > 0 {
						review.describeReview(body)
						review.Link = page.milestoneLink(review.Key)
					}
				}
			}
		}
	}
	if page.Preview.Body != "" {
		page.ReaderLink = page.documentLink(page.Selected.Key, page.MaterialKey, true, page.FlowLimit, "")
		page.ReaderBack = page.documentLink(page.Selected.Key, page.MaterialKey, false, page.FlowLimit, "reader-open")
		page.ReaderLabel = "查看" + page.Preview.Title
		if page.Kind == "requirement" || page.Kind == "design" {
			page.ReaderLabel = documentAction(page.Preview.Badge, page.Preview.Version)
		}
	}
	if page.Preview.Historical || page.Preview.Review {
		current := previewDocument(e, v, page.Kind, timelineNode{})
		if current.Body != "" {
			page.CurrentLabel = documentAction("当前稿", current.Version)
			page.CurrentLink = page.readerURL(page.Selected.Key, page.MaterialKey, true, page.FlowLimit, "", true)
		}
	}
	if page.MaterialKey != "" {
		page.CloseLink = page.documentLink("", "", false, page.FlowLimit, "material-"+page.Kind)
	}
	page.Reading = query.Get("mode") == "read" && page.Preview.Title != ""
	if page.Reading {
		if query.Get("draft") == "1" && (page.Preview.Historical || page.Preview.Review) {
			page.Preview = previewDocument(e, v, page.Kind, timelineNode{})
			page.ReaderBack = page.documentLink(page.Selected.Key, page.MaterialKey, false, page.FlowLimit, "reader-current")
		}
		if page.ReaderBack == "" {
			page.ReaderBack = page.documentLink(page.Selected.Key, page.MaterialKey, false, page.FlowLimit, "preview")
		}
		writePage(w, r, http.StatusOK, "reader", page)
		return
	}
	writePage(w, r, http.StatusOK, "detail", page)
}

func developmentCount(groups []reviewRepository) string {
	milestones := 0
	for _, group := range groups {
		milestones += len(group.Milestones)
	}
	return fmt.Sprintf("%d 个仓库 · %d 个里程碑", len(groups), milestones)
}

func (p detailPage) readMilestone(w http.ResponseWriter, req *http.Request, e entry, requested string) bool {
	for _, group := range p.ReviewGroups {
		for _, milestone := range group.Milestones {
			for _, review := range milestone.Rounds {
				if review.Key != requested {
					continue
				}
				body := review.read(e)
				p.Preview = documentPreview{Title: review.Repo + " / " + review.Milestone, Badge: review.Source, Message: review.Problem}
				p.ReviewFile = review.Path
				p.Preview.Body, p.Preview.Headings = renderDocument(body)
				p.ReaderBack = p.documentLink(p.Selected.Key, p.MaterialKey, false, p.FlowLimit, review.Anchor)
				writePage(w, req, http.StatusOK, "reader", p)
				return true
			}
		}
	}
	return false
}

func (p detailPage) milestoneLink(key string) string {
	target, _ := url.Parse(p.documentLink(p.Selected.Key, p.MaterialKey, true, p.FlowLimit, ""))
	q := target.Query()
	q.Set("review_item", key)
	target.RawQuery = q.Encode()
	return target.String()
}

func documentAction(label, version string) string {
	return strings.TrimSpace("查看" + label + " " + version)
}

const flowBatchSize = 10

// prepareFlow orders and paginates the one visible list without changing event identities.
func (p *detailPage) prepareFlow(query url.Values) {
	p.FlowCount = len(p.Record.History) - 1
	limit := flowBatchSize
	if requested, err := strconv.Atoi(query.Get("limit")); err == nil {
		limit = max(limit, requested)
	}
	// Older bookmarks can target an event in the previously expanded history.
	if query.Get("history") == "1" {
		limit = len(p.Nodes)
	}
	if i := slices.IndexFunc(p.Nodes, func(node timelineNode) bool { return node.Key == p.Selected.Key }); i > 0 {
		distance := len(p.Nodes) - i
		limit = max(limit, (distance+flowBatchSize-1)/flowBatchSize*flowBatchSize)
	}
	p.FlowLimit = min(limit, p.FlowCount)
	start := len(p.Nodes) - p.FlowLimit
	if start > 1 {
		next := min(p.FlowLimit+flowBatchSize, p.FlowCount)
		p.OlderLink = p.flowLink(p.Selected.Key, next, "event-"+p.Nodes[start].Key)
	}
	p.Nodes = append([]timelineNode{p.Nodes[0]}, p.Nodes[start:]...)
	for i := range p.Nodes {
		p.Nodes[i].Link = p.flowLink(p.Nodes[i].Key, p.FlowLimit, "preview")
	}
	if p.Selected.Key != "" {
		p.CloseLink = p.flowLink("", p.FlowLimit, "event-"+p.Selected.Key)
	}
}

func (p detailPage) flowLink(key string, limit int, anchor string) string {
	return p.documentLink(key, "", false, limit, anchor)
}

func (p detailPage) documentLink(key, material string, read bool, limit int, anchor string) string {
	return p.readerURL(key, material, read, limit, anchor, false)
}

func (p detailPage) readerURL(key, material string, read bool, limit int, anchor string, draft bool) string {
	q := p.Query.values()
	if key != "" {
		q.Set("node", key)
	}
	if review, ok := strings.CutPrefix(material, "review-"); ok {
		q.Set("review", review)
	} else if material != "" {
		q.Set("material", material)
	}
	if read {
		q.Set("mode", "read")
		if draft {
			q.Set("draft", "1")
		}
	}
	if limit > flowBatchSize {
		q.Set("limit", strconv.Itoa(limit))
	}
	return localURL(p.Prefix+"deliveries/"+p.ID, q, anchor)
}

func materialTitle(kind string) string {
	switch kind {
	case "requirement":
		return "需求文档"
	case "design":
		return "技术方案"
	case "tasks":
		return "任务进展"
	case "validation":
		return "验收材料"
	case "control":
		return "执行说明"
	case "completion":
		return "交付报告"
	default:
		return "资料"
	}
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
