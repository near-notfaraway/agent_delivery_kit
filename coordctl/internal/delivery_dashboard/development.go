package delivery_dashboard

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"example.com/agent_delivery_kit/coordctl/internal/delivery_control"
	"github.com/yuin/goldmark/ast"
	extensionast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

type activityView struct {
	Kind, At, Summary string
	Facts             []activityFact
}

type activityFact struct {
	Label  string
	Values []string
}

func activityDetails(a delivery_control.DashboardActivity) activityView {
	labels := map[string]string{
		"historical_event": "历史记录", "document_revision": "文档修订",
		"review_feedback": "评审反馈", "milestone_review": "里程碑评审",
	}
	out := activityView{Kind: labels[a.Kind], At: a.At, Summary: a.Summary}
	if out.Kind == "" {
		out.Kind = "阶段记录"
	}
	add := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" && value != a.Summary {
			value = clipped(value, 240)
			if i := slices.IndexFunc(out.Facts, func(f activityFact) bool { return f.Label == label }); i >= 0 {
				if !slices.Contains(out.Facts[i].Values, value) {
					out.Facts[i].Values = append(out.Facts[i].Values, value)
				}
			} else {
				out.Facts = append(out.Facts, activityFact{label, []string{value}})
			}
		}
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(a.Evidence, &fields) == nil && fields != nil {
		for _, item := range []struct{ key, label string }{
			{"repo", "仓库"}, {"milestone", "里程碑"}, {"document", "文档"},
			{"version", "版本"}, {"path", "文档位置"},
			{"result", "结果"}, {"status", "状态"}, {"decision_id", "决策"},
		} {
			if value := scalarText(fields[item.key]); value != "" {
				if item.key == "document" && (value == "requirement" || value == "design") {
					value = materialTitle(value)
				}
				add(item.label, value)
			}
		}
		for _, item := range []struct{ key, label string }{
			{"evidence", "资料依据"}, {"source", "来源"}, {"references", "参考"},
		} {
			for _, ref := range scalarList(fields[item.key], 6) {
				add(item.label, ref)
			}
		}
	} else {
		for _, ref := range scalarList(a.Evidence, 6) {
			add("资料依据", ref)
		}
	}
	return out
}

func scalarText(raw json.RawMessage) string {
	var value string
	_ = json.Unmarshal(raw, &value)
	return value
}

func scalarList(raw json.RawMessage, limit int) []string {
	if s := scalarText(raw); s != "" {
		return []string{s}
	}
	var values []json.RawMessage
	if json.Unmarshal(raw, &values) != nil {
		return nil
	}
	var result []string
	for _, value := range values {
		if s := scalarText(value); s != "" {
			result = append(result, s)
			if len(result) == limit {
				break
			}
		}
	}
	return result
}

func clipped(s string, limit int) string {
	i := 0
	for at := range s {
		if i == limit {
			return s[:at] + "…"
		}
		i++
	}
	return s
}

type reviewRepository struct {
	Name       string
	Milestones []reviewMilestone
}

type reviewMilestone struct {
	Name   string
	Rounds []*milestoneReview
}

type milestoneReview struct {
	Key, Anchor, Repo, Milestone, Path, Digest, At string
	Summary, Source, Problem, Link                 string
	Changes                                        []string
}

var (
	reviewAlias      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,79}$`)
	reviewM          = regexp.MustCompile(`^M[1-9][0-9]{0,5}$`)
	legacyReviewFile = regexp.MustCompile(`^reviews/([A-Za-z0-9][A-Za-z0-9_-]{0,79})-(M[1-9][0-9]{0,5})\.md$`)
	reviewSuffix     = regexp.MustCompile(`^(?:-[A-Za-z0-9][A-Za-z0-9_-]{0,63})?\.md$`)
	reviewSHA        = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func reviewGroups(v delivery_control.DashboardRecord, node string) []reviewRepository {
	known := make(map[string]int)
	for _, repo := range v.Repositories {
		if reviewAlias.MatchString(repo.Name) {
			known[repo.Name]++
		}
	}
	// Older graphs may use the repository alias as both task ID and worktree basename.
	for _, task := range v.Tasks {
		if _, registered := known[task.ID]; !registered && reviewAlias.MatchString(task.ID) &&
			(task.Worktree == task.ID || task.Worktree == "repos/"+task.ID) {
			known[task.ID] = 1
		}
	}
	isDevelopment := make(map[string]bool)
	for _, event := range v.History {
		isDevelopment[event.Key] = event.To == "developing"
	}
	byRepo := make(map[string]map[string][]*milestoneReview)
	legacySeen := make(map[string]bool)
	add := func(r *milestoneReview) {
		if byRepo[r.Repo] == nil {
			byRepo[r.Repo] = make(map[string][]*milestoneReview)
		}
		r.Anchor = fmt.Sprintf("milestone-review-%x", sha256.Sum256([]byte(r.Key)))
		byRepo[r.Repo][r.Milestone] = append(byRepo[r.Repo][r.Milestone], r)
	}
	for _, a := range v.Activities {
		if !isDevelopment[a.StageEntryID] || (node != "" && node != a.StageEntryID) {
			continue
		}
		if a.Kind == "milestone_review" {
			var facts struct {
				Repo      string `json:"repo"`
				Milestone string `json:"milestone"`
				Review    string `json:"review"`
				Digest    string `json:"content_sha256"`
			}
			if json.Unmarshal(a.Evidence, &facts) != nil || known[facts.Repo] != 1 || !reviewM.MatchString(facts.Milestone) {
				continue
			}
			r := &milestoneReview{Key: "record:" + a.ID, Repo: facts.Repo, Milestone: facts.Milestone,
				Summary: clipped(a.Summary, 400), At: a.At, Source: "登记的里程碑评审"}
			suffix, matches := strings.CutPrefix(facts.Review, "reviews/"+r.Repo+"-"+r.Milestone)
			if !matches || !reviewSuffix.MatchString(suffix) || !reviewSHA.MatchString(facts.Digest) {
				r.Problem = "评审稿未登记，或仓库、里程碑与摘要登记不符。"
			} else {
				r.Path, r.Digest = facts.Review, facts.Digest
			}
			add(r)
			continue
		}
		if a.Kind != "historical_event" {
			continue
		}
		var legacy struct {
			Evidence json.RawMessage `json:"evidence"`
		}
		if json.Unmarshal(a.Evidence, &legacy) != nil {
			continue
		}
		for _, path := range scalarList(legacy.Evidence, 32) {
			match := legacyReviewFile.FindStringSubmatch(path)
			if len(match) == 0 || known[match[1]] != 1 || legacySeen[path] {
				continue
			}
			legacySeen[path] = true
			add(&milestoneReview{Key: "legacy-review:" + path, Repo: match[1], Milestone: match[2],
				Path: path, At: a.At, Source: "历史活动引用 · 未冻结正文"})
		}
	}
	if node == "" {
		for _, repo := range v.Repositories {
			for _, m := range repo.Milestones {
				if known[repo.Name] != 1 || !reviewM.MatchString(m) || len(byRepo[repo.Name][m]) > 0 {
					continue
				}
				path := "reviews/" + repo.Name + "-" + m + ".md"
				add(&milestoneReview{Key: "legacy-review:" + path, Repo: repo.Name, Milestone: m,
					Path: path, Source: "当前登记 · 未绑定节点"})
			}
		}
	}
	var groups []reviewRepository
	for repo, milestones := range byRepo {
		group := reviewRepository{Name: repo}
		for name, rounds := range milestones {
			group.Milestones = append(group.Milestones, reviewMilestone{Name: name, Rounds: rounds})
		}
		slices.SortFunc(group.Milestones, func(a, b reviewMilestone) int {
			n, _ := strconv.Atoi(a.Name[1:])
			m, _ := strconv.Atoi(b.Name[1:])
			return n - m
		})
		groups = append(groups, group)
	}
	slices.SortFunc(groups, func(a, b reviewRepository) int { return strings.Compare(a.Name, b.Name) })
	return groups
}

func (r *milestoneReview) read(e entry) []byte {
	if r.Path == "" {
		return nil
	}
	body, err := readMarkdown(e, r.Path)
	if err != nil || strings.TrimSpace(string(body)) == "" {
		r.Problem = "本需求目录中没有可读取的评审稿。"
		return nil
	}
	if r.Digest != "" && fmt.Sprintf("%x", sha256.Sum256(body)) != r.Digest {
		r.Problem = "评审稿摘要不符，无法核验当次正文。"
		return nil
	}
	return body
}

// describeReview takes the title and change column only, never a review verdict.
func (r *milestoneReview) describeReview(body []byte) {
	if r.Summary != "" || len(body) == 0 {
		return
	}
	tree := markdown.Parser().Parse(text.NewReader(body))
	for node := tree.FirstChild(); node != nil; node = node.NextSibling() {
		if title, ok := node.(*ast.Heading); ok && title.Level == 1 && r.Summary == "" {
			r.Summary = clipped(string(title.Text(body)), 240)
		}
		table, ok := node.(*extensionast.Table)
		if !ok || len(r.Changes) > 0 {
			continue
		}
		header := table.FirstChild()
		if header == nil || header.FirstChild() == nil || strings.TrimSpace(string(header.FirstChild().Text(body))) != "本次改动" {
			continue
		}
		for row := header.NextSibling(); row != nil && len(r.Changes) < 4; row = row.NextSibling() {
			if cell := row.FirstChild(); cell != nil {
				if value := strings.TrimSpace(string(cell.Text(body))); value != "" {
					r.Changes = append(r.Changes, clipped(value, 150))
				}
			}
		}
	}
}
