package delivery_dashboard

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func writeFixture(t *testing.T, root, name, body string) {
	t.Helper()
	file := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func writeDeliveryFixture(t *testing.T, root, name, body string) {
	t.Helper()
	writeFixture(t, root, name, dashboardFixture(t, body))
}

func send(t *testing.T, h http.Handler, method, path, origin string, form url.Values, code int) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	// The browser consumes the fragment locally; it is not sent to the server.
	requestPath, _, _ := strings.Cut(html.UnescapeString(path), "#")
	r := httptest.NewRequest(method, "http://127.0.0.1:8888"+requestPath, body)
	r.RemoteAddr = "127.0.0.1:50000"
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != code {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, w.Code, code, w.Body.String())
	}
	return w
}

func assertText(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, text := range want {
		if !strings.Contains(body, text) {
			t.Errorf("page missing %q", text)
		}
	}
}

func TestDashboardNetworkAccessIsReadOnly(t *testing.T) {
	root := t.TempDir()
	writeDeliveryFixture(t, root, "demo/delivery.json", `{"name":"Network dashboard entry","status":"developing"}`)
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	const networkHost = "192.0.2.10:8888"
	request := func(method, host, path string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader("token="+h.(*handler).token))
		r.RemoteAddr = "192.0.2.20:50000"
		r.Header.Set("Origin", "http://"+host)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 8888}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	page := request("GET", networkHost, "/session/")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Network dashboard entry") ||
		strings.Contains(page.Body.String(), `id="import-open"`) || strings.Contains(page.Body.String(), `name="token"`) {
		t.Fatalf("network page did not show a read-only overview: %d", page.Code)
	}
	for _, action := range []string{"sources", "sources/pick"} {
		if w := request("POST", networkHost, "/session/"+action); w.Code != http.StatusForbidden {
			t.Errorf("remote action %s was not forbidden: %d", action, w.Code)
		}
	}
	if w := request("GET", "other.invalid:8888", "/session/"); w.Code != http.StatusForbidden {
		t.Errorf("unexpected Host accepted: %d", w.Code)
	}
	if w := request("GET", networkHost, "/"); w.Code != http.StatusNotFound {
		t.Errorf("session visible without its path: %d", w.Code)
	}
}

func TestOverviewImportAndRefresh(t *testing.T) {
	root, extra := t.TempDir(), t.TempDir()
	writeDeliveryFixture(t, root, "a/delivery.json", `{"name":"old-status","status":"repos_ready"}`)
	writeFixture(t, root, "a/validation/snapshot/delivery.json", `{"name":"exclude-snapshot","status":"completed"}`)
	writeFixture(t, root, "broken/delivery.json", `{`)
	writeDeliveryFixture(t, extra, "delivery.json", `{"name":"added-source","status":"preparing_control"}`)
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	response := send(t, h, "GET", "/session/", "", nil, 200)
	if response.Header().Get("Referrer-Policy") != "same-origin" {
		t.Fatal("referrer policy must preserve the Origin for same-origin form posts")
	}
	overview := response.Body.String()
	assertText(t, overview, "old-status", "broken", "repos_ready", "导入需求")
	if strings.Contains(overview, "exclude-snapshot") {
		t.Fatal("nested verification snapshot discovered")
	}
	fields := regexp.MustCompile(`name="token" value="([^"]+)"`).FindStringSubmatch(overview)
	if len(fields) != 2 {
		t.Fatal("missing import token")
	}
	form := url.Values{"kind": {"requirement"}, "path": {extra}, "token": {fields[1]}}
	send(t, h, "POST", "/session/sources", "http://example.invalid", form, 403)
	bad := url.Values{"kind": {"requirement"}, "path": {extra}, "token": {"invalid"}}
	send(t, h, "POST", "/session/sources", "http://127.0.0.1:8888", bad, 403)
	bad.Set("token", fields[1])
	bad.Set("path", "relative/path")
	feedback := send(t, h, "POST", "/session/sources?page=999", "http://127.0.0.1:8888", bad, 400)
	assertText(t, feedback.Body.String(), "请输入本机绝对目录路径", "1–1")
	w := send(t, h, "POST", "/session/sources", "http://127.0.0.1:8888", form, 303)
	if !strings.HasPrefix(w.Header().Get("Location"), "/session/") {
		t.Fatal("missing return to overview")
	}
	send(t, h, "POST", "/session/sources", "http://127.0.0.1:8888", form, 303)
	writeDeliveryFixture(t, extra, "valid/delivery.json", `{"name":"another-requirement","status":"completed"}`)
	writeFixture(t, extra, "invalid/delivery.json", `{`)
	form.Set("kind", "workspace")
	imported := send(t, h, "POST", "/session/sources", "http://127.0.0.1:8888", form, 303)
	importURL, err := url.Parse(imported.Header().Get("Location"))
	if err != nil || importURL.Query().Get("added") != "1" || importURL.Query().Get("failed") != "1" {
		t.Fatalf("import should report usable and unreadable records separately: %s", imported.Header().Get("Location"))
	}
	overview = send(t, h, "GET", "/session/?stage=preparing_control", "", nil, 200).Body.String()
	if strings.Count(overview, "added-source") != 1 || strings.Contains(overview, "old-status") {
		t.Fatal("status filter or import deduplication failed")
	}
	writeDeliveryFixture(t, extra, "delivery.json", `{"name":"changed-source","status":"developing"}`)
	overview = send(t, h, "GET", "/session/?stage=developing", "", nil, 200).Body.String()
	assertText(t, overview, "changed-source")
	send(t, h, "GET", "/other/", "", nil, 404)
	r := httptest.NewRequest("GET", "http://other.invalid/session/", nil)
	result := httptest.NewRecorder()
	h.ServeHTTP(result, r)
	if result.Code != http.StatusForbidden {
		t.Fatal("unexpected Host accepted")
	}
}

func TestPickDirectoryRequiresSessionAndDoesNotImport(t *testing.T) {
	const host, prefix, route = "127.0.0.1:8888", "/session/", "/session/sources/pick"
	root, picked := t.TempDir(), filepath.Join(t.TempDir(), "需求 & 目录")
	writeDeliveryFixture(t, picked, "delivery.json", `{"name":"picked-only","status":"preparing_control"}`)
	h, err := NewHandler(host, prefix, []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	// A native panel requires a desktop session, so exercise the HTTP flow with a controlled selection.
	pickCalls := 0
	path, pickErr := picked, error(nil)
	h.(*handler).directoryPicker = func(context.Context) (string, error) {
		pickCalls++
		return path, pickErr
	}
	overview := send(t, h, "GET", prefix, "", nil, 200).Body.String()
	assertText(t, overview, "选择目录", route)
	fields := regexp.MustCompile(`name="token" value="([^"]+)"`).FindStringSubmatch(overview)
	if len(fields) != 2 {
		t.Fatal("missing import token")
	}
	form := url.Values{"token": {fields[1]}}
	send(t, h, "GET", route, "", nil, 404)
	send(t, h, "POST", route, "http://example.invalid", form, 403)
	send(t, h, "POST", route, "http://"+host, url.Values{"token": {"invalid"}}, 403)
	if pickCalls != 0 {
		t.Fatal("an unauthorized request opened the directory picker")
	}
	response := send(t, h, "POST", route, "http://"+host, form, 200)
	var selection struct{ Path string }
	if err := json.Unmarshal(response.Body.Bytes(), &selection); err != nil || selection.Path != picked {
		t.Fatalf("unexpected directory selection %q: %v", response.Body.String(), err)
	}
	if overview := send(t, h, "GET", prefix, "", nil, 200).Body.String(); strings.Contains(overview, "picked-only") {
		t.Fatal("picking a directory imported it before confirmation")
	}
	form.Set("kind", "requirement")
	form.Set("path", selection.Path)
	send(t, h, "POST", prefix+"sources", "http://"+host, form, 303)
	assertText(t, send(t, h, "GET", prefix, "", nil, 200).Body.String(), "picked-only")

	path = ""
	send(t, h, "POST", route, "http://"+host, form, 204)
	pickErr = errors.New("desktop unavailable")
	send(t, h, "POST", route, "http://"+host, form, 503)
	h.(*handler).directoryPicker = nil
	send(t, h, "POST", route, "http://"+host, form, 503)
}

func TestDetailsKeepHistoryAndBindDocumentBytes(t *testing.T) {
	root := t.TempDir()
	body := "# Frozen document\n\n## Repeat heading\n\n## Repeat heading\n\n<script>bad()</script>\n\n![external](https://example.invalid/a.png)\n\n[link](https://example.invalid/)"
	writeFixture(t, root, "a/frozen.md", body)
	writeFixture(t, root, "a/requirement.md", "# Current draft")
	writeDeliveryFixture(t, root, "a/delivery.json", fmt.Sprintf(`{
		"name":"history-view","status":"verifying","documents":{"requirement":{"path":"requirement.md","version":"v2"}},
		"history":[{"to":"requirement_confirmed","at":"2026-12-20T12:00:00Z","approval_id":"rq"},
			{"to":"developing","at":"2026-12-20T13:00:00Z"},{"to":"verifying","at":"2026-12-20T13:00:00Z","reason":"first round"},{"to":"developing","at":"2026-12-20T13:00:00Z","reason":"rework reason"},{"to":"verifying","at":"2026-12-20T13:00:00Z","reason":"second round"}],
		"approvals":[{"id":"rq","stage":"requirement","version":"v1","at":"2026-12-20T12:00:00Z","reviewer":"user","evidence":"approved","document_snapshot":"frozen.md","content_sha256":"%x"}]
	}`, sha256.Sum256([]byte(body))))
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	overview := send(t, h, "GET", "/session/", "", nil, 200).Body.String()
	details := regexp.MustCompile(`href="(/session/deliveries/[^"?]+)"`).FindStringSubmatch(overview)
	if len(details) != 2 {
		t.Fatal("no detail link")
	}
	page := send(t, h, "GET", details[1], "", nil, 200).Body.String()
	assertText(t, page, "first round", "rework reason", "second round", "verifying", "requirement_confirmed")
	node := details[1] + "?node=s1"
	preview := send(t, h, "GET", node, "", nil, 200).Body.String()
	assertText(t, preview, "查看当时确认稿 v1", "查看当前稿 v2", "2026-12-20 20:00:00", "流转依据", `aria-label="关闭详情"`)
	for _, unwanted := range []string{"Frozen document", "阅读全文", "预览正文"} {
		if strings.Contains(preview, unwanted) {
			t.Fatalf("sidebar exposed %q", unwanted)
		}
	}
	reader := send(t, h, "GET", node+"&mode=read&q=history-view&stage=verifying", "", nil, 200).Body.String()
	assertText(t, reader, "返回原节点", "当时确认稿", "正文版本 v1", `id="heading-2"`, `id="heading-3"`, `href="#heading-2"`, `href="#heading-3"`, "stage=verifying#reader-open", `href="https://example.invalid/"`)
	if strings.Contains(reader, "状态流转") || strings.Contains(reader, "Current draft") {
		t.Fatal("a dedicated historical reader must only show the approved text")
	}
	working := send(t, h, "GET", details[1]+"?material=requirement&mode=read", "", nil, 200).Body.String()
	assertText(t, working, "当前工作稿", "正文版本 v2", "Current draft")
	if strings.Contains(reader, "<script>bad()") || strings.Contains(reader, "<img") {
		t.Fatal("unsafe or remote document markup was rendered")
	}
	writeFixture(t, root, "a/frozen.md", "# Replaced")
	preview = send(t, h, "GET", node, "", nil, 200).Body.String()
	assertText(t, preview, "查看当前稿", "快照摘要不符")
	if strings.Contains(preview, "Current draft") {
		t.Fatal("historical confirmation fell back to working draft")
	}
	if err := os.Remove(filepath.Join(root, "a", "requirement.md")); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside.md")
	writeFixture(t, root, "outside.md", "OUTSIDE_CONTENT")
	if err := os.Symlink(outside, filepath.Join(root, "a", "requirement.md")); err != nil {
		t.Fatal(err)
	}
	preview = send(t, h, "GET", details[1]+"?material=requirement&mode=read", "", nil, 200).Body.String()
	if strings.Contains(preview, "OUTSIDE_CONTENT") {
		t.Fatal("escaped document root")
	}
	assertText(t, preview, "文档不可用")
}

func TestTaskInformationUsesScopedJobAndPreservesHistoricalStage(t *testing.T) {
	root := t.TempDir()
	foreign := t.TempDir()
	outside := filepath.Join(foreign, "job.json")
	writeFixture(t, foreign, "job.json", `{"version":1,"name":"unsafe","tasks":[{"id":"OUTSIDE_TASK","repo":"/tmp/repo","status":"claimed"}]}`)
	writeDeliveryFixture(t, root, "safe/delivery.json", `{"name":"scoped-job","status":"developing","control":{"job":"control/job.json"},"history":[{"to":"repos_ready"},{"to":"control_ready"},{"to":"releasing"},{"to":"developing","reason":"scope check"}],"repositories":[{"alias":"demo-repo","branch":"feat/job","base_ref":"origin/main","base_commit":"baseline-hash"}]}`)
	writeFixture(t, root, "safe/control/job.json", `{"version":1,"name":"scoped-job","tasks":[{"id":"prerequisite","repo":"/tmp/repo","status":"claimed"},{"id":"blocked-task","repo":"/tmp/repo","status":"pending","depends_on":["prerequisite"]}]}`)
	writeFixture(t, root, "safe/control/decisions.jsonl", `{"id":"decision-id","task_id":"blocked-task","needs_approval":true}`)
	writeDeliveryFixture(t, root, "unsafe/delivery.json", fmt.Sprintf(`{"name":"unsafe","status":"developing","control":{"job":%q}}`, outside))
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	page := send(t, h, "GET", "/session/", "", nil, 200).Body.String()
	detailURL := func(name string) string {
		match := regexp.MustCompile(`href="(/session/deliveries/[^"]+)" data-delivery-link><span>` + regexp.QuoteMeta(name)).FindStringSubmatch(page)
		if len(match) != 2 {
			t.Fatalf("no detail link for %s", name)
		}
		return match[1]
	}
	safe := detailURL("scoped-job")
	if strings.Contains(page, `id="filter-releasing"`) {
		t.Fatal("retired stage is still offered as a current-stage filter")
	}
	filtered := send(t, h, "GET", "/session/?q=decision-id", "", nil, 200).Body.String()
	assertText(t, filtered, "1 项需求", "确认决策", "#"+decisionAnchor("decision-id"))
	if strings.Contains(filtered, ">决策 decision-id<") {
		t.Fatal("raw decision ID should not be a table action label")
	}
	detail := send(t, h, "GET", safe, "", nil, 200).Body.String()
	assertText(t, detail, "scope check", "发布中（历史状态）")
	repo := send(t, h, "GET", safe+"?node=s1", "", nil, 200).Body.String()
	assertText(t, repo, "demo-repo", "feat/job", "origin/main", "baseline-hash")
	tasks := send(t, h, "GET", safe+"?material=tasks", "", nil, 200).Body.String()
	assertText(t, tasks, "blocked-task", "decision-id", "等待前置任务：prerequisite")
	unsafe := detailURL("unsafe")
	view := send(t, h, "GET", unsafe+"?material=tasks", "", nil, 200).Body.String()
	assertText(t, view, "任务图不可用")
	if strings.Contains(view, "OUTSIDE_TASK") {
		t.Fatal("out-of-directory task graph was read")
	}
}

func TestFlowShowsRecentTransitionsAndKeepsOlderSelection(t *testing.T) {
	root := t.TempDir()
	var history []string
	for i := 1; i <= 24; i++ {
		stage := "verifying"
		if i%2 != 0 {
			stage = "developing"
		}
		history = append(history, fmt.Sprintf(`{"to":%q,"reason":"reason-%02d","evidence":"evidence-%02d"}`, stage, i, i))
	}
	writeDeliveryFixture(t, root, "a/delivery.json", `{"name":"flow-list","status":"verifying","history":[`+strings.Join(history, ",")+`]}`)
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	overview := send(t, h, "GET", "/session/", "", nil, 200).Body.String()
	path := regexp.MustCompile(`href="(/session/deliveries/[^"]+)"`).FindStringSubmatch(overview)[1]
	body := send(t, h, "GET", path, "", nil, 200).Body.String()
	first, last := strings.Index(body, "reason-15"), strings.Index(body, "reason-24")
	if first < 0 || last <= first || strings.Count(body, "reason-24") != 1 ||
		strings.Contains(body, "reason-14") || strings.Contains(body, "evidence-24") ||
		strings.Count(body, `id="event-`) != 11 {
		t.Fatal("expected one list with the latest ten transitions and their reasons only")
	}
	assertText(t, body, "状态流转", "加载更早记录", "<strong>集成验收</strong>")
	if strings.Contains(body, "代码开发 → 集成验收") {
		t.Fatal("flow rows should only name the entered state")
	}
	creation := send(t, h, "GET", path+"?node=s0", "", nil, 200).Body.String()
	if strings.Count(creation, `id="event-`) != 11 || !strings.Contains(creation, "共 24 次流转") {
		t.Fatal("selecting creation should not consume or expand the transition page")
	}
	older := regexp.MustCompile(`class="secondary flow-more" href="([^"]+)"`).FindStringSubmatch(body)
	if len(older) != 2 {
		t.Fatal("missing progressively enhanced older-page link")
	}
	body = send(t, h, "GET", older[1], "", nil, 200).Body.String()
	if strings.Count(body, `id="event-`) != 21 || !strings.Contains(body, "reason-05") || strings.Contains(body, "reason-04") {
		t.Fatal("expected the next ten transitions in the same list")
	}
	body = send(t, h, "GET", path+"?history=1", "", nil, 200).Body.String()
	if strings.Count(body, `id="event-`) != 25 {
		t.Fatal("legacy history URL should retain access to all events")
	}
	nodes := regexp.MustCompile(`id="event-([^"]+)"`).FindAllStringSubmatch(body, -1)
	body = send(t, h, "GET", path+"?node="+nodes[1][1], "", nil, 200).Body.String()
	assertText(t, body, `id="event-`+nodes[1][1]+`"`, "evidence-01", "关闭详情", "来自 已初始化")
	if strings.Contains(body, "evidence-24") {
		t.Fatal("only the selected event's full evidence should be rendered")
	}
}

func TestStageDetailsSelectSourcesReviewAndConfirmedContent(t *testing.T) {
	root := t.TempDir()
	frozen := "# ORIGINAL_CONFIRMED"
	writeFixture(t, root, "a/sources/index.md", "# REQUIREMENT_SOURCE")
	writeFixture(t, root, "a/requirement.md", "# CURRENT_REVIEW")
	writeFixture(t, root, "a/confirmed.md", frozen)
	writeDeliveryFixture(t, root, "a/delivery.json", fmt.Sprintf(`{"name":"detail-stages","status":"blocked","resume_status":"verifying",
		"documents":{"requirement":{"path":"requirement.md","version":"v2","review_status":"awaiting_review","revisions":[{"version":"v0","change":"REVISION_NOTE"}]}},
		"history":[{"to":"analyzing_requirement"},{"to":"awaiting_requirement_review","reason":"v0.1 送审"},{"to":"requirement_confirmed","at":"2026-12-20T12:00:00Z","approval_id":"r"},{"to":"verifying","at":"2026-12-20T13:00:00Z"},{"to":"blocked","at":"2026-12-20T13:00:00Z"}],
		"blockers":[{"id":"all","reason":"STAGE_BLOCK","unblock_condition":"UNBLOCK_STEP"}],
		"approvals":[{"id":"r","stage":"requirement","version":"v1","at":"2026-12-20T12:00:00Z","reviewer":"user","evidence":"approved","document_snapshot":"confirmed.md","content_sha256":"%x"}]}`, sha256.Sum256([]byte(frozen))))
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	overview := send(t, h, "GET", "/session/", "", nil, 200).Body.String()
	path := regexp.MustCompile(`href="(/session/deliveries/[^"]+)"`).FindStringSubmatch(overview)[1]
	side := func(i int) string {
		page := send(t, h, "GET", fmt.Sprintf("%s?node=s%d", path, i), "", nil, 200).Body.String()
		_, result, ok := strings.Cut(page, `<aside class="surface inspector`)
		if !ok {
			t.Fatal("missing sidebar")
		}
		return result
	}
	analysis := side(1)
	assertText(t, analysis, "查看需求来源")
	if strings.Contains(analysis, "CURRENT_REVIEW") || strings.Contains(analysis, "REQUIREMENT_SOURCE") {
		t.Fatal("analysis should link to sources without embedding document text")
	}
	waiting := side(2)
	assertText(t, waiting, "v0.1 送审", "评审材料", `class="muted">未登记该节点的送审快照`, "查看当前稿 v2", "版本记录", "REVISION_NOTE", "v1")
	if strings.Contains(waiting, "CURRENT_REVIEW") || strings.Contains(waiting, "查看当时送审稿") {
		t.Fatal("historical review must not substitute a working draft")
	}
	current := send(t, h, "GET", path+"?node=s2&draft=1&limit=20&mode=read", "", nil, 200).Body.String()
	assertText(t, current, "CURRENT_REVIEW", "正文版本 v2", "node=s2#reader-current")
	assertText(t, side(3), "查看当时确认稿 v1")
	assertText(t, side(5), "阶段暂停", "集成验收", "STAGE_BLOCK", "UNBLOCK_STEP")
}
