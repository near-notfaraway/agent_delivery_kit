package delivery_dashboard

import (
	"crypto/sha256"
	"fmt"
	"html"
	"io"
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

func send(t *testing.T, h http.Handler, method, path, origin string, form url.Values, code int) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	// The browser consumes the fragment locally; it is not sent to the server.
	requestPath, _, _ := strings.Cut(html.UnescapeString(path), "#")
	r := httptest.NewRequest(method, "http://127.0.0.1:8888"+requestPath, body)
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

func TestOverviewImportAndRefresh(t *testing.T) {
	root, extra := t.TempDir(), t.TempDir()
	writeFixture(t, root, "a/delivery.json", `{"name":"old-status","status":"repos_ready"}`)
	writeFixture(t, root, "a/validation/snapshot/delivery.json", `{"name":"exclude-snapshot","status":"completed"}`)
	writeFixture(t, root, "broken/delivery.json", `{`)
	writeFixture(t, extra, "delivery.json", `{"name":"added-source","status":"preparing_control"}`)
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
	send(t, h, "POST", "/session/sources", "http://127.0.0.1:8888", bad, 400)
	w := send(t, h, "POST", "/session/sources", "http://127.0.0.1:8888", form, 303)
	if !strings.HasPrefix(w.Header().Get("Location"), "/session/") {
		t.Fatal("missing return to overview")
	}
	send(t, h, "POST", "/session/sources", "http://127.0.0.1:8888", form, 303)
	writeFixture(t, extra, "valid/delivery.json", `{"name":"another-requirement","status":"completed"}`)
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
	writeFixture(t, extra, "delivery.json", `{"name":"changed-source","status":"developing"}`)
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

func TestDetailsKeepHistoryAndBindDocumentBytes(t *testing.T) {
	root := t.TempDir()
	body := "# Frozen document\n\n<script>bad()</script>\n\n![external](https://example.invalid/a.png)\n\n[link](https://example.invalid/)"
	writeFixture(t, root, "a/frozen.md", body)
	writeFixture(t, root, "a/requirement.md", "# Current draft")
	writeFixture(t, root, "a/delivery.json", fmt.Sprintf(`{
		"name":"history-view","status":"verifying","documents":{"requirement":{"path":"requirement.md","version":"v2"}},
		"history":[{"to":"requirement_confirmed","at":"2026-12-20T12:00:00Z","approval_id":"rq"},
			{"from":"developing","to":"verifying","reason":"first round"},{"from":"verifying","to":"developing","reason":"rework reason"},{"from":"developing","to":"verifying","reason":"second round"}],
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
	nodes := regexp.MustCompile(`href="([^"]+\?node=[^"]+)"`).FindAllStringSubmatch(page, -1)
	if len(nodes) < 4 {
		t.Fatal("missing event links")
	}
	node := nodes[0][1]
	preview := send(t, h, "GET", node, "", nil, 200).Body.String()
	assertText(t, preview, "Frozen document", "当时确认稿", "v1", "href=\"https://example.invalid/\"")
	if strings.Contains(preview, "<script>bad()") || strings.Contains(preview, "<img") {
		t.Fatal("unsafe or remote document markup was rendered")
	}
	writeFixture(t, root, "a/frozen.md", "# Replaced")
	preview = send(t, h, "GET", node, "", nil, 200).Body.String()
	assertText(t, preview, "Current draft", "无法核实或读取当时版本")
	if err := os.Remove(filepath.Join(root, "a", "requirement.md")); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside.md")
	writeFixture(t, root, "outside.md", "OUTSIDE_CONTENT")
	if err := os.Symlink(outside, filepath.Join(root, "a", "requirement.md")); err != nil {
		t.Fatal(err)
	}
	preview = send(t, h, "GET", node, "", nil, 200).Body.String()
	if strings.Contains(preview, "OUTSIDE_CONTENT") {
		t.Fatal("escaped document root")
	}
	assertText(t, preview, "文档不可用")
}

func TestTaskInformationUsesScopedLegacyGraph(t *testing.T) {
	root := t.TempDir()
	foreign := t.TempDir()
	outside := filepath.Join(foreign, "job.json")
	writeFixture(t, foreign, "job.json", `{"version":1,"name":"unsafe","tasks":[{"id":"OUTSIDE_TASK","repo":"/tmp/repo","status":"claimed"}]}`)
	writeFixture(t, root, "safe/delivery.json", `{"name":"legacy-test","status":"developing","control":{"project":"control/project.json"},"history":[{"to":"repos_ready"},{"to":"control_ready"},{"to":"developing","reason":"scope check"}],"repositories":[{"alias":"demo-repo","branch":"feat/job","base_ref":"origin/main","baseline_commit":"baseline-hash"}]}`)
	writeFixture(t, root, "safe/control/project.json", `{"version":1,"name":"legacy-test","tasks":[{"id":"prerequisite","repo":"/tmp/repo","status":"claimed"},{"id":"blocked-task","repo":"/tmp/repo","status":"pending","depends_on":["prerequisite"]}]}`)
	writeFixture(t, root, "safe/control/decisions.jsonl", `{"id":"decision-id","task_id":"blocked-task","needs_approval":true}`)
	writeFixture(t, root, "unsafe/delivery.json", fmt.Sprintf(`{"name":"unsafe","status":"developing","control":{"job":%q}}`, outside))
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	page := send(t, h, "GET", "/session/", "", nil, 200).Body.String()
	detailURL := func(name string) string {
		match := regexp.MustCompile(`href="(/session/deliveries/[^"]+)">` + name).FindStringSubmatch(page)
		if len(match) != 2 {
			t.Fatalf("no detail link for %s", name)
		}
		return match[1]
	}
	safe := detailURL("legacy-test")
	detail := send(t, h, "GET", safe, "", nil, 200).Body.String()
	nodes := regexp.MustCompile(`href="([^"]+\?node=[^"]+)"`).FindAllStringSubmatch(detail, -1)
	if len(nodes) < 3 {
		t.Fatal("missing repository, control or task node")
	}
	repo := send(t, h, "GET", nodes[0][1], "", nil, 200).Body.String()
	assertText(t, repo, "demo-repo", "feat/job", "origin/main", "baseline-hash")
	tasks := send(t, h, "GET", nodes[2][1], "", nil, 200).Body.String()
	assertText(t, tasks, "blocked-task", "decision-id", "等待前置任务：prerequisite")
	unsafe := detailURL("unsafe")
	view := send(t, h, "GET", unsafe+"?node=current", "", nil, 200).Body.String()
	assertText(t, view, "任务图不可用")
	if strings.Contains(view, "OUTSIDE_TASK") {
		t.Fatal("out-of-directory task graph was read")
	}
}

func TestFlowShowsRecentTransitionsAndKeepsOlderSelection(t *testing.T) {
	root := t.TempDir()
	var history []string
	for i := 1; i <= 24; i++ {
		// Repeated destinations are separate events; their recorded order is authoritative.
		history = append(history, fmt.Sprintf(`{"from":"developing","to":"verifying","reason":"reason-%02d","evidence":"evidence-%02d"}`, i, i))
	}
	writeFixture(t, root, "a/delivery.json", `{"name":"flow-list","status":"verifying","history":[`+strings.Join(history, ",")+`]}`)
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
		strings.Count(body, `id="event-`) != 10 {
		t.Fatal("expected one list with the latest ten transitions and their reasons only")
	}
	assertText(t, body, "状态流转", "加载更早记录", "<strong>集成验收</strong>")
	if strings.Contains(body, "代码开发 → 集成验收") {
		t.Fatal("flow rows should only name the entered state")
	}
	older := regexp.MustCompile(`class="secondary flow-more" href="([^"]+)"`).FindStringSubmatch(body)
	if len(older) != 2 {
		t.Fatal("missing progressively enhanced older-page link")
	}
	body = send(t, h, "GET", older[1], "", nil, 200).Body.String()
	if strings.Count(body, `id="event-`) != 20 || !strings.Contains(body, "reason-05") || strings.Contains(body, "reason-04") {
		t.Fatal("expected the next ten transitions in the same list")
	}
	body = send(t, h, "GET", path+"?history=1", "", nil, 200).Body.String()
	if strings.Count(body, `id="event-`) != 24 {
		t.Fatal("legacy history URL should retain access to all events")
	}
	nodes := regexp.MustCompile(`id="event-([^"]+)"`).FindAllStringSubmatch(body, -1)
	body = send(t, h, "GET", path+"?node="+nodes[0][1], "", nil, 200).Body.String()
	assertText(t, body, `id="event-`+nodes[0][1]+`"`, "evidence-01", "关闭详情", "<dt>来自</dt><dd>代码开发</dd>")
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
	writeFixture(t, root, "a/delivery.json", fmt.Sprintf(`{"name":"detail-stages","status":"blocked","resume_status":"verifying",
		"documents":{"requirement":{"path":"requirement.md","version":"v2","review_status":"awaiting_review","revisions":[{"version":"v0","change":"REVISION_NOTE"}]}},
		"history":[{"to":"analyzing_requirement"},{"to":"awaiting_requirement_review"},{"to":"requirement_confirmed","at":"2026-12-20T12:00:00Z","approval_id":"r"},{"from":"verifying","to":"blocked"}],
		"blockers":[{"id":"all","reason":"STAGE_BLOCK","unblock_condition":"UNBLOCK_STEP"}],
		"approvals":[{"id":"r","stage":"requirement","version":"v1","at":"2026-12-20T12:00:00Z","reviewer":"user","evidence":"approved","document_snapshot":"confirmed.md","content_sha256":"%x"}]}`, sha256.Sum256([]byte(frozen))))
	h, err := NewHandler("127.0.0.1:8888", "/session/", []Source{{Kind: "workspace", Path: root}})
	if err != nil {
		t.Fatal(err)
	}
	overview := send(t, h, "GET", "/session/", "", nil, 200).Body.String()
	path := regexp.MustCompile(`href="(/session/deliveries/[^"]+)"`).FindStringSubmatch(overview)[1]
	body := send(t, h, "GET", path, "", nil, 200).Body.String()
	nodes := regexp.MustCompile(`href="([^"]+\?node=[^"]+)"`).FindAllStringSubmatch(body, -1)
	if len(nodes) != 4 {
		t.Fatalf("want four stage nodes, got %d", len(nodes))
	}
	side := func(i int) string {
		page := send(t, h, "GET", nodes[i][1], "", nil, 200).Body.String()
		_, result, ok := strings.Cut(page, `<aside class="surface inspector"`)
		if !ok {
			t.Fatal("missing sidebar")
		}
		return result
	}
	analysis := side(0)
	assertText(t, analysis, "需求来源", "REQUIREMENT_SOURCE")
	if strings.Contains(analysis, "CURRENT_REVIEW") {
		t.Fatal("analysis should show sources, not the review draft")
	}
	assertText(t, side(1), "CURRENT_REVIEW", "历史版本", "REVISION_NOTE", "v1")
	assertText(t, side(2), "ORIGINAL_CONFIRMED", "当时确认稿")
	assertText(t, side(3), "阶段暂停", "集成验收", "STAGE_BLOCK", "UNBLOCK_STEP")
}
