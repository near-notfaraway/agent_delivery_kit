package delivery_dashboard

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strings"
	"testing"
)

func TestReviewShowsSubmittedBytesButCurrentMaterialsShowWorkingDraft(t *testing.T) {
	root := t.TempDir()
	body := "# SUBMITTED_BYTES\n"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	snapshot := "control/documents/" + digest + ".md"
	writeFixture(t, root, "a/"+snapshot, body)
	writeFixture(t, root, "a/requirement.md", "# UNSENT_WORKING_BYTES")
	candidate := fmt.Sprintf(`{"version":"v1","path":%q,"content_sha256":%q}`, snapshot, digest)
	writeDeliveryFixture(t, root, "a/delivery.json", fmt.Sprintf(`{"name":"review","status":"awaiting_requirement_review","documents":{"requirement":{"version":"v1","path":"requirement.md","review_status":"awaiting_confirmation","review_candidate":%s}},"history":[{"to":"awaiting_requirement_review","review_candidate":%s}]}`, candidate, candidate))
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	found := send(t, h, "GET", "/session/", "", nil, 200).Body.String()
	assertText(t, found, "review=requirement#preview")
	canonical, err := normalizeSource(Source{Kind: "requirement", Path: root + "/a"})
	if err != nil {
		t.Fatal(err)
	}
	path := "/session/deliveries/" + entryFor(canonical.Path).ID
	for _, selection := range []string{"node=s1", "review=requirement"} {
		page := send(t, h, "GET", path+"?"+selection+"&mode=read", "", nil, 200).Body.String()
		assertText(t, page, "当前送审稿", "SUBMITTED_BYTES")
		if strings.Contains(page, "UNSENT_WORKING_BYTES") {
			t.Fatal("review page showed bytes that were not submitted")
		}
	}
	current := send(t, h, "GET", path+"?material=requirement&mode=read", "", nil, 200).Body.String()
	assertText(t, current, "当前工作稿", "UNSENT_WORKING_BYTES")
	writeDeliveryFixture(t, root, "a/delivery.json", fmt.Sprintf(`{"name":"review","status":"developing","documents":{"requirement":{"version":"v2","path":"requirement.md"}},"history":[{"to":"awaiting_requirement_review","review_candidate":%s},{"to":"developing"}]}`, candidate))
	side := send(t, h, "GET", path+"?node=s1", "", nil, 200).Body.String()
	assertText(t, side, "查看当时送审稿 v1", "查看当前稿 v2")
	reader := send(t, h, "GET", path+"?node=s1&mode=read", "", nil, 200).Body.String()
	assertText(t, reader, "当时送审稿", "SUBMITTED_BYTES")
	if strings.Contains(reader, "UNSENT_WORKING_BYTES") {
		t.Fatal("historical review substituted the current draft")
	}
}

func TestHistoricalDesignUsesApprovalMetadata(t *testing.T) {
	root := t.TempDir()
	body := "# HISTORICAL_DESIGN\n"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	writeFixture(t, root, "a/historical.md", body)
	writeDeliveryFixture(t, root, "a/delivery.json", fmt.Sprintf(`{"name":"design","status":"design_confirmed","documents":{"design":{"version":"v2","path":"design.md","requirement_version":"WORKING_REQUIREMENT","online_url":"https://example.invalid/working"}},"history":[{"to":"design_confirmed","approval_id":"design-v1"}],"approvals":[{"id":"design-v1","stage":"design","version":"v1","requirement_version":"APPROVED_REQUIREMENT","at":"2026-12-20T00:20:00Z","reviewer":"user","evidence":"approval","document_snapshot":"historical.md","content_sha256":%q}]}`, digest))
	source, err := normalizeSource(Source{Kind: "requirement", Path: root + "/a"})
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{source})
	if err != nil {
		t.Fatal(err)
	}
	page := send(t, h, "GET", "/session/deliveries/"+entryFor(source.Path).ID+"?node=s1&mode=read", "", nil, 200).Body.String()
	assertText(t, page, "当时确认稿", "APPROVED_REQUIREMENT")
	if strings.Contains(page, "WORKING_REQUIREMENT") || strings.Contains(page, "example.invalid/working") {
		t.Fatal("historical design substituted working metadata")
	}
}

func TestDevelopmentMilestonesLinkOnlyScopedReviews(t *testing.T) {
	root := t.TempDir()
	report := "# Alpha changes\n\nUnique review body\n"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(report)))
	body := dashboardFixture(t, `{"status":"developing","repositories":[{"alias":"alpha"},{"alias":"beta","current_milestone":"M2"}],"history":[{"to":"developing"},{"to":"verifying"},{"to":"developing"}]}`)
	body = strings.Replace(body, `"activities":[]`, fmt.Sprintf(`"activities":[
		{"id":"alpha-m1","kind":"milestone_review","stage_entry_id":"s1","at":"2026-12-20T00:31:00Z","summary":"Refine the model","evidence":{"repo":"alpha","milestone":"M1","review":"reviews/alpha-M1-r1.md","content_sha256":%q}},
		{"id":"beta-m3","kind":"milestone_review","stage_entry_id":"s1","at":"2026-12-20T00:31:00Z","summary":"Bad review pointer","evidence":{"repo":"beta","milestone":"M3","review":"reviews/alpha-M1-r1.md","content_sha256":%q}},
		{"id":"legacy-1","kind":"historical_event","stage_entry_id":"s1","at":"2026-12-20T00:32:00Z","summary":"Prepared second change","evidence":{"reason":"DO_NOT_REPEAT","evidence":["reviews/alpha-M2.md","reviews/beta-M1.md","reviews/unknown-M1.md"]}},
		{"id":"legacy-2","kind":"historical_event","stage_entry_id":"s3","at":"2026-12-20T00:33:00Z","summary":"Later round","evidence":{"evidence":["reviews/alpha-M3.md"],"internal":"DO_NOT_DUMP"}}
	]`, digest, digest), 1)
	writeFixture(t, root, "a/delivery.json", body)
	writeFixture(t, root, "a/reviews/alpha-M1-r1.md", report)
	writeFixture(t, root, "a/reviews/alpha-M2.md", "# Model compatibility\n\n| 本次改动 | 解决的问题 |\n|---|---|\n| Preserve old models | Compatibility |")
	writeFixture(t, root, "a/reviews/beta-M1.md", "# Other repository")
	writeFixture(t, root, "a/reviews/beta-M2.md", "# Registered outside transition history")
	writeFixture(t, root, "a/reviews/alpha-M3.md", "# Later report")
	writeFixture(t, root, "a/reviews/unknown-M1.md", "# Unregistered repository")
	source, err := normalizeSource(Source{Kind: "requirement", Path: root + "/a"})
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{source})
	if err != nil {
		t.Fatal(err)
	}
	path := "/session/deliveries/" + entryFor(source.Path).ID
	page := send(t, h, "GET", path+"?node=s1", "", nil, 200).Body.String()
	assertText(t, page, "Refine the model", "Model compatibility", "Preserve old models", "Other repository", "查看评审全文", "代码开发", "tone-active", "阶段活动", "资料依据")
	for _, banned := range []string{"Unique review body", "Later report", "Unregistered repository", "Registered outside transition history", "DO_NOT_REPEAT", "DO_NOT_DUMP"} {
		if strings.Contains(page, banned) {
			t.Fatalf("detail exposed %q", banned)
		}
	}
	current := send(t, h, "GET", path+"?material=tasks", "", nil, 200).Body.String()
	assertText(t, current, "Registered outside transition history", "当前登记 · 未绑定节点", "Later report")
	assertText(t, page, "本次开发节点", "2 个仓库 · 4 个里程碑", "全部开发资料（2 个仓库 · 6 个里程碑）")
	assertText(t, current, "全部开发资料", "2 个仓库 · 6 个里程碑")
	reader := send(t, h, "GET", path+"?node=s1&review_item=record%3Aalpha-m1&mode=read", "", nil, 200).Body.String()
	anchor := fmt.Sprintf("milestone-review-%x", sha256.Sum256([]byte("record:alpha-m1")))
	assertText(t, page, `id="`+anchor+`"`)
	assertText(t, reader, "alpha / M1", "Unique review body", "node=s1#"+anchor)
	crossRepo := send(t, h, "GET", path+"?node=s1&review_item=record%3Abeta-m3&mode=read", "", nil, 200).Body.String()
	assertText(t, crossRepo, "仓库、里程碑与摘要登记不符")
	if strings.Contains(crossRepo, "Unique review body") {
		t.Fatal("read a review belonging to a different repository")
	}
	wrong := send(t, h, "GET", path+"?node=s3&review_item=record%3Aalpha-m1&mode=read", "", nil, 200).Body.String()
	assertText(t, wrong, "所选里程碑评审不属于此处")
	if strings.Contains(wrong, "Unique review body") {
		t.Fatal("read a review belonging to a different stage entry")
	}
	writeFixture(t, root, "a/reviews/alpha-M1-r1.md", "# Replaced review")
	changed := send(t, h, "GET", path+"?node=s1&review_item=record%3Aalpha-m1&mode=read", "", nil, 200).Body.String()
	assertText(t, changed, "评审稿摘要不符")
	if strings.Contains(changed, "Replaced review") {
		t.Fatal("read overwritten review bytes")
	}
}

func TestOverviewShowsLocalMinuteWithOriginalTimestamp(t *testing.T) {
	root := t.TempDir()
	writeDeliveryFixture(t, root, "demo/delivery.json", `{"name":"demo","status":"init","updated_at":"2026-12-21T19:02:37Z"}`)
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	page := send(t, h, "GET", "/session/", "", nil, 200).Body.String()
	assertText(t, page, `datetime="2026-12-21T19:02:37Z" title="2026-12-21T19:02:37Z">2026-12-22 03:02</time>`, `aria-describedby="overview-timezone"`)
	if strings.Count(page, "北京时间") != 1 {
		t.Fatal("overview should state its time zone exactly once")
	}
}

func dashboardFixture(t *testing.T, body string) string {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &fields); err != nil {
		t.Fatal(err)
	}
	set := func(m map[string]json.RawMessage, key string, value any) { m[key], _ = json.Marshal(value) }
	set(fields, "schema_version", 2)
	set(fields, "activities", []any{})
	const created = "2026-12-20T00:00:00Z"
	set(fields, "created_at", created)
	if fields["updated_at"] == nil {
		set(fields, "updated_at", "2026-12-21T00:00:00Z")
	}
	var history []map[string]json.RawMessage
	_ = json.Unmarshal(fields["history"], &history)
	history = append([]map[string]json.RawMessage{{"to": json.RawMessage(`"init"`), "at": json.RawMessage(`"` + created + `"`)}}, history...)
	if len(history) == 1 && string(fields["status"]) != `"init"` {
		history = append(history, map[string]json.RawMessage{"to": fields["status"]})
	}
	for i, event := range history {
		set(event, "id", fmt.Sprintf("s%d", i))
		event["from"] = json.RawMessage(`null`)
		if i > 0 {
			event["from"] = history[i-1]["to"]
		}
		if event["at"] == nil {
			set(event, "at", "2026-12-20T00:30:00Z")
		}
		if event["evidence"] == nil {
			set(event, "evidence", "fixture")
		}
		if event["reason"] == nil {
			set(event, "reason", "fixture")
		}
	}
	set(fields, "history", history)
	out, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestOverviewStageUnionAndSearchScopedMetrics(t *testing.T) {
	root := t.TempDir()
	for i, row := range []struct{ name, stage, at string }{
		{"共同 开发", "developing", "2026-12-20T10:00:00+08:00"},
		{"共同 阻塞", "blocked", "2026-12-20T03:00:00Z"},
		{"共同 结项", "completed", "2026-12-20T01:00:00Z"},
		{"共同 等待需求", "awaiting_requirement_review", "2026-12-20T01:00:00Z"},
		{"共同 等待方案", "awaiting_design_review", "2026-12-20T01:00:00Z"},
		{"独立 等待", "awaiting_design_review", "2026-12-20T01:00:00Z"},
		{"独立 开发", "developing", "2026-12-20T01:00:00Z"},
	} {
		extra := ""
		if i == 0 {
			extra = `,"blockers":[{"reason":"单任务受阻","task_ids":["api"]}]`
		}
		writeFixture(t, root, fmt.Sprintf("r%d/delivery.json", i), dashboardFixture(t, fmt.Sprintf(`{"name":%q,"status":%q,"updated_at":%q%s}`, row.name, row.stage, row.at, extra)))
	}
	writeFixture(t, root, "legacy/delivery.json", `{"name":"旧记录","status":"developing"}`)
	writeDeliveryFixture(t, root, "retired-stage/delivery.json", `{"name":"共同 旧阶段","status":"releasing"}`)
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	body := send(t, h, "GET", "/session/?q=%E5%85%B1%E5%90%8C&stage=blocked&stage=developing&stage=blocked&sort=updated&dir=asc", "", nil, 200).Body.String()
	assertText(t, body, `data-metric="all"`, `data-metric="completed"`, "2 项需求", "共同 开发", "共同 阻塞", "legacy")
	if strings.Contains(body, "共同 结项") || strings.Contains(body, "共同 等待") || strings.Contains(body, "独立 开发") || strings.Index(body, "共同 开发") > strings.Index(body, "共同 阻塞") {
		t.Fatal("stage union or chronological ordering is incorrect")
	}
	assertText(t, body, `data-metric="all" ><span class="">全部需求</span><strong>5</strong>`,
		`data-metric="waiting" ><span class="waiting">待确认或评审</span><strong>2</strong>`,
		`data-metric="blocked" ><span class="blocked">阻塞中需求</span><strong>1</strong>`,
		`data-metric="completed" ><span class="done">已结项需求</span><strong>1</strong>`, "retired-stage")
	if got := strings.Count(body, `class="metric-icon" width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"`); got != 4 {
		t.Fatalf("got %d decorative metric icons, want one per metric", got)
	}
	clicked := followOverviewLink(t, h, body, `data-metric="waiting"`)
	assertText(t, clicked, "2 项需求", "共同 等待需求", "共同 等待方案",
		`data-metric="waiting" aria-current="true"`, `aria-sort="ascending"`, `value="共同"`)
	if strings.Contains(clicked, "共同 开发") || strings.Contains(clicked, "共同 阻塞") || strings.Contains(clicked, "共同 结项") || strings.Contains(clicked, "独立 ") {
		t.Fatal("waiting card did not replace the stage filter while preserving search")
	}
	assertText(t, body, `id="stage-summary" aria-hidden="true">2`, `id="stage-option-search" type="search"`, `id="stage-empty" role="status"`, `form="overview-filters" type="submit"`, "已选 2 个阶段")
	assertText(t, followOverviewLink(t, h, body, "data-clear-stages"), `id="stage-summary" aria-hidden="true">不限`, `aria-sort="ascending"`, `value="共同"`, "5 项需求")
	body = send(t, h, "GET", "/session/?stage=awaiting_code_review", "", nil, 200).Body.String()
	assertText(t, body, "所选状态不存在", "0 项需求")
}

func TestOverviewStageSummaryNamesSingleSelection(t *testing.T) {
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ query, summary, description string }{
		{"", "不限", "不限阶段"},
		{"?stage=analyzing_requirement", "需求分析", "已选：需求分析"},
		{"?stage=preparing_control", "控制文件准备中", "已选：控制文件准备中"},
		{"?stage=analyzing_requirement&stage=developing", "2", "已选 2 个阶段"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			body := send(t, h, "GET", "/session/"+tc.query, "", nil, 200).Body.String()
			assertText(t, body, `id="stage-summary" aria-hidden="true">`+tc.summary+`</span>`,
				`id="stage-selection">`+tc.description+`</span>`)
		})
	}
}

func TestOverviewPaginationAndReturn(t *testing.T) {
	root := t.TempDir()
	for i := range 23 {
		writeFixture(t, root, fmt.Sprintf("r%02d/delivery.json", i), dashboardFixture(t,
			fmt.Sprintf(`{"name":"Paged delivery %02d","status":"developing","updated_at":"2026-12-20T01:%02d:00Z","documents":{"requirement":{"version":"v1","path":"requirement.md"}}}`, i, i)))
		writeFixture(t, root, fmt.Sprintf("r%02d/requirement.md", i), "# Page fixture")
	}
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	base := "/session/?dir=asc&q=Paged&sort=updated"
	for _, tc := range []struct{ query, total string }{
		{"?q=missing", "0 项需求"},
		{"?q=Paged+delivery+0", "10 项需求"},
	} {
		page := send(t, h, "GET", "/session/"+tc.query, "", nil, 200).Body.String()
		assertText(t, page, tc.total)
		_, nav, found := strings.Cut(page, `<nav class="pagination" id="overview-pagination" aria-label="需求列表分页" hidden>`)
		contents, _, closed := strings.Cut(nav, "</nav>")
		if !found || !closed || strings.TrimSpace(contents) != "" {
			t.Errorf("%s: expected an empty, hidden pagination container for live replacement", tc.query)
		}
	}
	body := send(t, h, "GET", base+"&page=2", "", nil, 200).Body.String()
	assertText(t, body, "23 项需求", "11–20", "Paged delivery 10", "Paged delivery 19", "第 2 页，共 3 页")
	if strings.Count(body, `data-delivery-link`) != 10 || strings.Contains(body, "Paged delivery 09") || strings.Contains(body, "Paged delivery 20") {
		t.Fatal("page 2 does not contain exactly the next ten sorted rows")
	}
	detail := followOverviewLink(t, h, body, "data-delivery-link")
	assertText(t, detail, `page=2&amp;q=Paged&amp;sort=updated#row-`, `material=tasks&amp;page=2&amp;q=Paged`)
	source, err := normalizeSource(Source{Kind: "requirement", Path: root + "/r10"})
	if err != nil {
		t.Fatal(err)
	}
	rowPath := "/session/deliveries/" + entryFor(source.Path).ID
	reader := send(t, h, "GET", rowPath+"?dir=asc&material=requirement&mode=read&page=2&q=Paged&sort=updated", "", nil, 200).Body.String()
	assertText(t, reader, "Page fixture", `material=requirement&amp;page=2&amp;q=Paged&amp;sort=updated#reader-open`)
	back := followOverviewLink(t, h, detail, "data-overview-back")
	assertText(t, back, "11–20", "Paged delivery 10")
	first := followOverviewLink(t, h, body, `data-sort="updated"`)
	assertText(t, first, "1–10", "Paged delivery 22", "最近更新：降序", "第 1 页，共 3 页")
	filtered := followOverviewLink(t, h, body, `data-metric="all"`)
	assertText(t, filtered, "1–10", "Paged delivery 00", "最近更新：升序")
	next := followOverviewLink(t, h, body, `data-page="next"`)
	assertText(t, next, "21–23", "Paged delivery 22", "第 3 页，共 3 页")
	if strings.Count(next, `data-delivery-link`) != 3 {
		t.Fatal("last page does not contain the remaining rows")
	}
	clamped := send(t, h, "GET", base+"&page=999", "", nil, 302)
	if got := clamped.Header().Get("Location"); got != "/session/?dir=asc&page=3&q=Paged&sort=updated" {
		t.Fatalf("out-of-range page redirects to %q", got)
	}
	empty := send(t, h, "GET", "/session/?q=missing&page=2", "", nil, 302)
	if got := empty.Header().Get("Location"); got != "/session/?q=missing" {
		t.Fatalf("empty results redirect to %q", got)
	}
}

func followOverviewLink(t *testing.T, h http.Handler, body, attribute string) string {
	t.Helper()
	before, _, ok := strings.Cut(body, `" `+attribute)
	if !ok {
		t.Fatalf("missing link %s", attribute)
	}
	i := strings.LastIndex(before, `href="`)
	if i == -1 {
		t.Fatalf("missing href for %s", attribute)
	}
	return send(t, h, "GET", html.UnescapeString(before[i+len(`href="`):]), "", nil, 200).Body.String()
}

func TestOverviewSortLinksKeepBothDirectionsVisible(t *testing.T) {
	root := t.TempDir()
	writeDeliveryFixture(t, root, "older/delivery.json", `{"name":"Older active work","status":"developing","updated_at":"2026-12-21T00:00:00Z"}`)
	writeDeliveryFixture(t, root, "newer/delivery.json", `{"name":"Newer completed work","status":"completed","updated_at":"2026-12-22T00:00:00Z"}`)
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	body := send(t, h, "GET", "/session/", "", nil, 200).Body.String()
	const icon = `<svg class="sort-indicator" width="14" height="14" viewBox="0 0 14 14" aria-hidden="true"`
	assertText(t, body, `id="sort-updated" aria-sort="descending"`, "最近更新：降序", "Older active work", "Newer completed work")
	if strings.Index(body, "Newer completed work") > strings.Index(body, "Older active work") {
		t.Fatal("default ordering did not put the most recently updated record first")
	}
	body = send(t, h, "GET", "/session/?q=demo&stage=developing", "", nil, 200).Body.String()
	body = followOverviewLink(t, h, body, `data-sort="updated"`)
	assertText(t, body, `id="sort-updated" aria-sort="ascending"`, "最近更新：升序")
	for _, field := range []string{"created", "updated", "created"} {
		for _, dir := range []string{"descending", "ascending"} {
			body = followOverviewLink(t, h, body, `data-sort="`+field+`"`)
			assertText(t, body, `id="sort-`+field+`" aria-sort="`+dir+`"`, `value="demo"`, `value="developing" checked`)
			if strings.Count(body, "aria-sort=") != 1 || strings.Count(body, icon) != 2 {
				t.Fatal("only one column may be marked sorted; both indicators must remain visible")
			}
		}
	}
}
