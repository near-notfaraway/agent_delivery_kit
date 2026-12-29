package delivery_dashboard

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"html/template"
	"net/url"
	"path/filepath"
	"strings"

	"example.com/agent_delivery_kit/coordctl/internal/delivery_control"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// documentPreview identifies the exact rendered bytes and their recorded status.
type documentPreview struct {
	Title              string        // Document kind in the workspace.
	Badge              string        // Current, historical or unavailable.
	Version            string        // Version of the rendered bytes.
	HistoricalVersion  string        // Recorded expected version if falling back.
	ConfirmedAt        string        // Recorded approval timestamp.
	Message            string        // Reason for fallback or unavailability.
	OnlineURL          string        // Optional verified-shape existing link.
	RequirementVersion string        // Registered design input version.
	Body               template.HTML // Goldmark output under the passive document policy.
	Headings           []documentHeading
	Historical         bool
	Review             bool
	MissingSubmission  bool
}

type documentHeading struct{ ID, Text string }

// previewDocument binds any historical preview to both its approval and the bytes read.
func previewDocument(e entry, v delivery_control.DashboardRecord, kind string, node timelineNode) documentPreview {
	doc := v.Documents[kind]
	out := documentPreview{Title: materialTitle(kind), Badge: "文档不可用"}
	if node.To == kind+"_confirmed" {
		out.Historical = true
		approval, ok := v.HistoricalApproval(kind, node.Key)
		if !ok {
			out.Message = "无法核实当时版本：确认节点未绑定唯一有效的整稿批准。"
			return out
		}
		out.HistoricalVersion, out.ConfirmedAt = approval.Version, approval.At
		out.RequirementVersion = approval.RequirementVersion
		if approval.Snapshot == "" || approval.Digest == "" {
			out.Message = "无法核实当时版本：整稿批准没有登记快照及摘要。"
			return out
		}
		data, err := readMarkdown(e, approval.Snapshot)
		if err != nil {
			out.Message = "无法读取当时版本：" + err.Error()
			return out
		}
		if approval.Digest != fmt.Sprintf("%x", sha256.Sum256(data)) {
			out.Message = "无法核实当时版本：快照摘要不符。"
			return out
		}
		out.Body, out.Headings = renderDocument(data)
		out.Badge, out.Version = "当时确认稿", approval.Version
		return out
	}
	if node.To == "awaiting_"+kind+"_review" {
		c := node.ReviewCandidate
		out.Review, out.Badge = true, "送审稿不可用"
		if c.Version == "" {
			out.MissingSubmission = true
			out.Message = "未登记该节点的送审快照。"
			return out
		}
		badge := "当时送审稿"
		if node.Current && c == doc.ReviewCandidate {
			badge = "当前送审稿"
		}
		return previewSubmitted(e, out, c.Version, c.Path, c.Digest, badge)
	}
	if kind == "design" {
		out.RequirementVersion = doc.RequirementVersion
	}
	if httpsURL(doc.OnlineURL) {
		out.OnlineURL = doc.OnlineURL
	}
	if doc.Path == "" || (doc.Version == "" && (doc.ReviewStatus == "" || doc.ReviewStatus == "not_started")) {
		out.Badge, out.Message = "尚未形成", "尚未登记可阅读的工作稿。"
	} else if data, err := readMarkdown(e, doc.Path); err == nil {
		out.Body, out.Headings = renderDocument(data)
		out.Badge, out.Version = "当前工作稿", doc.Version
		switch node.To {
		case "designing":
			if node.Current && doc.ReviewStatus == "drafting" {
				out.Badge = "当前方案草稿"
			} else {
				out.Message = "以下为当前登记方案，未绑定到当次设计。"
			}
		}
	} else {
		out.Message = "已登记但读取失败：" + err.Error()
	}
	return out
}

func previewReviewCandidate(e entry, doc delivery_control.DashboardDocument, kind string) documentPreview {
	out := documentPreview{Title: materialTitle(kind), Badge: "送审稿不可用", Review: true}
	c := doc.ReviewCandidate
	if c.Version != doc.Version ||
		(doc.ReviewStatus != "awaiting_review" && doc.ReviewStatus != "awaiting_confirmation") {
		out.Message = "没有登记与当前评审相符的送审稿。"
		return out
	}
	return previewSubmitted(e, out, c.Version, c.Path, c.Digest, "当前送审稿")
}

func previewSubmitted(e entry, out documentPreview, version, path, digest, badge string) documentPreview {
	if version == "" || digest == "" || path != "control/documents/"+digest+".md" {
		out.Message = "未登记可核验的送审快照。"
		return out
	}
	data, err := readMarkdown(e, path)
	if err != nil {
		out.Message = "无法读取送审稿：" + err.Error()
		return out
	}
	if digest != fmt.Sprintf("%x", sha256.Sum256(data)) {
		out.Message = "无法核实送审稿：快照摘要不符。"
		return out
	}
	out.Body, out.Headings = renderDocument(data)
	out.Badge, out.Version = badge, version
	return out
}

func previewSources(e entry, v delivery_control.DashboardRecord) documentPreview {
	path := v.SourceIndex
	if path == "" {
		path = "sources/index.md"
	}
	out := documentPreview{Title: "需求来源"}
	if data, err := readMarkdown(e, path); err == nil {
		out.Badge = "当前来源索引"
		out.Body, out.Headings = renderDocument(data)
		return out
	}
	if len(v.Sources) > 0 {
		out.Badge = "当前登记的来源"
		return out
	}
	if data, err := readMarkdown(e, v.Documents["requirement"].Path); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "|") {
				cells := strings.Split(line, "|")
				if len(cells) >= 4 && strings.TrimSpace(cells[1]) == "输入来源" {
					out.Badge, out.Body = "需求稿登记的来源", renderMarkdown([]byte(strings.TrimSpace(cells[2])))
					return out
				}
			}
		}
	}
	out.Message = "未找到可读取的来源索引，也没有登记来源说明。"
	return out
}

func previewMaterial(e entry, title, path string) documentPreview {
	out := documentPreview{Title: title, Badge: "当前资料"}
	if path == "" {
		out.Message = "尚未形成：没有登记材料路径。"
	} else if httpsURL(path) {
		out.OnlineURL = path
	} else if data, err := readMarkdown(e, path); err != nil {
		out.Message = "已登记但读取失败：" + err.Error()
	} else {
		out.Body, out.Headings = renderDocument(data)
	}
	return out
}

func readMarkdown(e entry, path string) ([]byte, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown":
		return e.read(path)
	default:
		return nil, errUnavailableDocument
	}
}

func httpsURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

// passiveMarkdown removes embeds and restricts navigation before rendering.
type passiveMarkdown struct{}

func (passiveMarkdown) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	var remove []ast.Node
	_ = ast.Walk(doc, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
		if !enter {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Image:
			remove = append(remove, node)
			return ast.WalkSkipChildren, nil
		case *ast.Link:
			dest := string(node.Destination)
			if !strings.HasPrefix(dest, "#") && !httpsURL(dest) {
				remove = append(remove, node)
			}
		case *ast.AutoLink:
			if !httpsURL(string(node.URL(reader.Source()))) {
				remove = append(remove, node)
			}
		}
		return ast.WalkContinue, nil
	})
	for _, node := range remove {
		parent := node.Parent()
		if _, isImage := node.(*ast.Image); !isImage {
			for child := node.FirstChild(); child != nil; child = node.FirstChild() {
				node.RemoveChild(node, child)
				parent.InsertBefore(parent, node, child)
			}
		}
		parent.RemoveChild(parent, node)
	}
}

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(passiveMarkdown{}, 10))))

func renderMarkdown(data []byte) template.HTML {
	body, _ := renderDocument(data)
	return body
}

func renderDocument(data []byte) (template.HTML, []documentHeading) {
	doc := markdown.Parser().Parse(text.NewReader(data))
	var headings []documentHeading
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if title, ok := n.(*ast.Heading); ok && entering {
			id := fmt.Sprintf("heading-%d", len(headings)+1)
			title.SetAttributeString("id", []byte(id))
			headings = append(headings, documentHeading{id, string(title.Text(data))})
		}
		return ast.WalkContinue, nil
	})
	var out bytes.Buffer
	if err := markdown.Renderer().Render(&out, data, doc); err != nil {
		return "", nil
	}
	return template.HTML(out.String()), headings
}
