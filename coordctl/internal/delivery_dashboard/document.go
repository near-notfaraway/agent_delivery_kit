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
}

// previewDocument binds any historical preview to both its approval and the bytes read.
func previewDocument(e entry, v delivery_control.DashboardRecord, kind string, node timelineNode) documentPreview {
	doc := v.Documents[kind]
	out := documentPreview{Title: "需求文档", Badge: "文档不可用"}
	if kind == "design" {
		out.Title = "技术方案"
		out.RequirementVersion = doc.RequirementVersion
	}
	if httpsURL(doc.OnlineURL) {
		out.OnlineURL = doc.OnlineURL
	}
	approval, ok := v.HistoricalApproval(kind, node.Key)
	if ok {
		out.HistoricalVersion, out.ConfirmedAt = approval.Version, approval.At
		path := approval.Snapshot
		if path == "" {
			path = doc.Path
		}
		if data, err := readMarkdown(e, path); err == nil && strings.EqualFold(approval.Digest, fmt.Sprintf("%x", sha256.Sum256(data))) {
			out.Body = renderMarkdown(data)
			out.Badge, out.Version = "当时确认稿", approval.Version
			return out
		}
	}
	if data, err := readMarkdown(e, doc.Path); err == nil {
		out.Badge, out.Version, out.Body = "当前文档", doc.Version, renderMarkdown(data)
		switch node.To {
		case kind + "_confirmed":
			out.Message = "无法核实或读取当时版本，下方为当前正文。"
			if (!ok || approval.Digest == "") && registeredConfirmation(v, kind, node) {
				out.Badge = "当前已确认版本"
				out.Message = "按交付记录显示当前已确认版本；未核验当时文件字节。"
			}
		case "awaiting_" + kind + "_review":
			if node.Current && (doc.ReviewStatus == "" || strings.HasPrefix(doc.ReviewStatus, "awaiting_")) {
				out.Badge = "当前待评审稿"
			} else {
				out.Message = "以下为当前登记稿，未绑定到当次评审。"
			}
		case "designing":
			if node.Current && doc.ReviewStatus == "drafting" {
				out.Badge = "当前方案草稿"
			} else {
				out.Message = "以下为当前登记方案，未绑定到当次设计。"
			}
		}
	} else {
		out.Message = "文档不可用：未登记，或文件不在可读取范围内。"
	}
	return out
}

func registeredConfirmation(v delivery_control.DashboardRecord, kind string, node timelineNode) bool {
	doc := v.Documents[kind]
	if doc.ReviewStatus != "confirmed" || doc.Version == "" || doc.Version != doc.ConfirmedVersion {
		return false
	}
	if node.Current {
		return true
	}
	for i := len(v.History) - 1; i >= 0; i-- {
		if v.History[i].To == node.To {
			return v.History[i].Key == node.Key
		}
	}
	return false
}

func previewSources(e entry, v delivery_control.DashboardRecord) documentPreview {
	path := v.SourceIndex
	if path == "" {
		path = "sources/index.md"
	}
	out := documentPreview{Title: "需求来源"}
	if data, err := readMarkdown(e, path); err == nil {
		out.Badge, out.Body = "当前来源索引", renderMarkdown(data)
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

func renderMaterial(e entry, path string) template.HTML {
	if body, err := readMarkdown(e, path); err == nil {
		return renderMarkdown(body)
	}
	return ""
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
	var out bytes.Buffer
	if err := markdown.Convert(data, &out); err != nil {
		return ""
	}
	return template.HTML(out.String())
}
