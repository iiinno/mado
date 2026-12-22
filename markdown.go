package main

import (
	"bytes"
	stdhtml "html"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"go.abhg.dev/goldmark/wikilink"
	xhtml "golang.org/x/net/html"
)

type Heading struct {
	Level int    `json:"l"`
	Text  string `json:"t"`
	ID    string `json:"id"`
}

// ---- 見出しのID。日本語を残すため、標準の英数字だけの規則を置き換える ----

type headingIDs map[string]int

func (h headingIDs) Generate(value []byte, _ ast.NodeKind) []byte {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(string(value))) {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), unicode.IsMark(r), r == '-', r == '_':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte('-')
		}
	}
	id := b.String()
	if id == "" {
		id = "section"
	}
	n := h[id]
	h[id]++
	if n > 0 {
		id += "-" + strconv.Itoa(n)
	}
	return []byte(id)
}
func (h headingIDs) Put(v []byte) { h[string(v)]++ }

// ---- 数式。中身を Markdown として解釈させず、そのまま KaTeX に渡す ----

var kindMath = ast.NewNodeKind("Math")

type mathNode struct {
	ast.BaseInline
	tex     []byte
	display bool
}

func (*mathNode) Kind() ast.NodeKind        { return kindMath }
func (n *mathNode) Dump(src []byte, lv int) { ast.DumpHelper(n, src, lv, nil, nil) }

type mathInline struct{}

func (mathInline) Trigger() []byte { return []byte{'$'} }
func (mathInline) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, _ := block.PeekLine()
	if bytes.HasPrefix(line, []byte("$$")) {
		if end := bytes.Index(line[2:], []byte("$$")); end > 0 {
			block.Advance(end + 4)
			return &mathNode{tex: line[2 : 2+end], display: true}
		}
		return nil
	}
	// 「$5 から $10」のような金額を数式にしない。
	if len(line) < 3 || line[1] == ' ' {
		return nil
	}
	for i := 1; i < len(line); i++ {
		if line[i] == '\\' {
			i++
			continue
		}
		if line[i] == '$' {
			if line[i-1] == ' ' || i == 1 || (i+1 < len(line) && line[i+1] >= '0' && line[i+1] <= '9') {
				return nil
			}
			block.Advance(i + 1)
			return &mathNode{tex: line[1:i]}
		}
	}
	return nil
}

var kindMathBlock = ast.NewNodeKind("MathBlock")

type mathBlock struct{ ast.BaseBlock }

func (*mathBlock) Kind() ast.NodeKind        { return kindMathBlock }
func (*mathBlock) IsRaw() bool               { return true }
func (n *mathBlock) Dump(src []byte, lv int) { ast.DumpHelper(n, src, lv, nil, nil) }

type mathBlockParser struct{}

func (mathBlockParser) Trigger() []byte { return []byte{'$'} }
func (mathBlockParser) Open(_ ast.Node, r text.Reader, _ parser.Context) (ast.Node, parser.State) {
	line, _ := r.PeekLine()
	if strings.TrimSpace(string(line)) != "$$" {
		return nil, parser.NoChildren
	}
	return &mathBlock{}, parser.NoChildren
}
func (mathBlockParser) Continue(n ast.Node, r text.Reader, _ parser.Context) parser.State {
	line, seg := r.PeekLine()
	if strings.TrimSpace(string(line)) == "$$" {
		r.AdvanceToEOL()
		return parser.Close
	}
	n.Lines().Append(seg)
	return parser.Continue | parser.NoChildren
}
func (mathBlockParser) Close(ast.Node, text.Reader, parser.Context) {}
func (mathBlockParser) CanInterruptParagraph() bool                 { return true }
func (mathBlockParser) CanAcceptIndentedLine() bool                 { return false }

// ---- GitHub の [!NOTE] 形式の注意書き ----

var alertRe = regexp.MustCompile(`^\[!(\w+)\][+-]?[ \t]*(.*?)\s*$`)

var alertNames = map[string]string{
	"note": "メモ", "info": "情報", "tip": "ヒント", "important": "重要", "warning": "注意", "caution": "警告",
}

type alerts struct{}

func (alerts) Transform(doc *ast.Document, r text.Reader, _ parser.Context) {
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		q, ok := n.(*ast.Blockquote)
		if !entering || !ok {
			return ast.WalkContinue, nil
		}
		p, ok := q.FirstChild().(*ast.Paragraph)
		if !ok || p.Lines().Len() == 0 {
			return ast.WalkContinue, nil
		}
		first := p.Lines().At(0)
		m := alertRe.FindSubmatch(first.Value(r.Source()))
		if m == nil {
			return ast.WalkContinue, nil
		}
		kind, title := strings.ToLower(string(m[1])), string(m[2])
		if title == "" {
			title = alertNames[kind]
		}
		if title == "" {
			title = string(m[1])
		}
		if _, known := alertNames[kind]; !known {
			kind = "note"
		}
		q.SetAttributeString("class", []byte("alert "+kind))
		q.SetAttributeString("data-title", []byte(title))
		for c := p.FirstChild(); c != nil; {
			next := c.NextSibling()
			t, isText := c.(*ast.Text)
			p.RemoveChild(p, c)
			if isText && (t.SoftLineBreak() || t.HardLineBreak()) {
				break
			}
			c = next
		}
		return ast.WalkContinue, nil
	})
}

// ---- 描画 ----

type nodeHTML struct{}

func (nodeHTML) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindMath, func(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			m := n.(*mathNode)
			class := "math"
			if m.display {
				class = "math display"
			}
			w.WriteString(`<span class="` + class + `">` + stdhtml.EscapeString(string(m.tex)) + `</span>`)
		}
		return ast.WalkSkipChildren, nil
	})
	reg.Register(kindMathBlock, func(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			w.WriteString(`<div class="math display">` + stdhtml.EscapeString(blockText(n, src)) + "</div>\n")
		}
		return ast.WalkSkipChildren, nil
	})
	reg.Register(ast.KindFencedCodeBlock, func(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		lang := strings.ToLower(string(n.(*ast.FencedCodeBlock).Language(src)))
		code := blockText(n, src)
		switch lang {
		case "mermaid":
			w.WriteString(`<pre class="chart">` + stdhtml.EscapeString(code) + "</pre>\n")
		case "math", "latex-math":
			w.WriteString(`<div class="math display">` + stdhtml.EscapeString(code) + "</div>\n")
		default:
			w.WriteString(`<pre class="code"><code>` + snippetHTML(code, lang) + "</code></pre>\n")
		}
		return ast.WalkSkipChildren, nil
	})
}

func blockText(n ast.Node, src []byte) string {
	var b strings.Builder
	for i := range n.Lines().Len() {
		seg := n.Lines().At(i)
		b.Write(seg.Value(src))
	}
	return b.String()
}

// noteResolver は [[名前]] を実在するファイルに結び付ける。
type noteResolver struct{ find func(target string) string }

func (r noteResolver) ResolveWikilink(n *wikilink.Node) ([]byte, error) {
	dest := ""
	if len(n.Target) > 0 {
		if p := r.find(string(n.Target)); p != "" {
			dest = (&url.URL{Path: p}).EscapedPath()
		}
	}
	if len(n.Fragment) > 0 {
		dest += "#" + url.PathEscape(strings.ReplaceAll(strings.ToLower(string(n.Fragment)), " ", "-"))
	}
	return []byte(dest), nil
}

// sanitizer は、手元のMarkdownでも他人のリポジトリ由来でありうるため、必ず通す。
var sanitizer = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	// class と data- を自由に許すと、文書がこのアプリの画面や操作になりすませる。
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^(code|chart|front|math( display)?|alert \w+|footnote[\w-]*|[cksnfta]|ins|del)$`)).Globally()
	p.AllowAttrs("data-title").OnElements("blockquote")
	p.AllowAttrs("align").Globally()
	p.AllowAttrs("id").Matching(regexp.MustCompile(`^\S+$`)).Globally()
	p.AllowDataURIImages()
	p.AllowURLSchemes("http", "https", "mailto", "file", "data")
	p.AllowElements("details", "summary", "figure", "figcaption", "mark", "kbd", "picture", "input", "section")
	p.AllowAttrs("open").OnElements("details")
	p.AllowAttrs("type").Matching(regexp.MustCompile(`^checkbox$`)).OnElements("input")
	p.AllowAttrs("checked", "disabled").OnElements("input")
	p.AllowAttrs("srcset", "media").OnElements("source")
	p.RequireNoFollowOnLinks(false)
	return p
}()

var lineSuffix = regexp.MustCompile(`:(\d+)(?::\d+)?$`)

// localTarget は文書内のリンク先を絶対パスと行番号に直す。外部URLなら ok が false。
func localTarget(ref, dir string) (path, frag string, ok bool) {
	u, err := url.Parse(ref)
	if err != nil || (u.Scheme != "" && u.Scheme != "file") || u.Host != "" || u.Path == "" {
		return "", "", false
	}
	path, frag = u.Path, u.Fragment
	if m := lineSuffix.FindStringSubmatch(path); m != nil {
		path = strings.TrimSuffix(path, m[0])
		frag = "L" + m[1]
	}
	if !strings.HasPrefix(path, "/") {
		path = filepath.Join(dir, path)
	}
	return filepath.Clean(path), frag, true
}

func appURL(prefix, path, frag string) string {
	s := prefix + (&url.URL{Path: path}).EscapedPath()
	if frag != "" {
		s += "#" + url.PathEscape(frag)
	}
	return s
}

// relink はリンクと画像の行き先をこのアプリのURLに直し、IDに接頭辞を付けて画面側のIDと分ける。
func relink(src, dir string) string {
	z := xhtml.NewTokenizer(strings.NewReader(src))
	var b strings.Builder
	b.Grow(len(src) + len(src)/8)
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			return b.String()
		}
		if tt != xhtml.StartTagToken && tt != xhtml.SelfClosingTagToken {
			b.Write(z.Raw())
			continue
		}
		t := z.Token()
		var extra []xhtml.Attribute
		kept := t.Attr[:0]
		for _, a := range t.Attr {
			switch a.Key {
			case "id":
				a.Val = "u-" + a.Val
			case "srcset":
				continue // 相対パスを直しきれないので、src だけを使う
			case "href":
				if frag, isFrag := strings.CutPrefix(a.Val, "#"); isFrag {
					if dec, err := url.PathUnescape(frag); err == nil {
						frag = dec
					}
					a.Val = "#u-" + frag
				} else if p, frag, ok := localTarget(a.Val, dir); ok {
					a.Val = appURL("/f", p, frag)
					extra = append(extra, xhtml.Attribute{Key: "data-p", Val: p})
				} else {
					extra = append(extra, xhtml.Attribute{Key: "target", Val: "_blank"}, xhtml.Attribute{Key: "rel", Val: "noopener noreferrer"})
				}
			case "src":
				if p, _, ok := localTarget(a.Val, dir); ok {
					a.Val = appURL("/raw", p, "")
				}
			case "target", "rel":
				continue
			}
			kept = append(kept, a)
		}
		if t.Data == "img" {
			extra = append(extra, xhtml.Attribute{Key: "loading", Val: "lazy"}, xhtml.Attribute{Key: "decoding", Val: "async"})
		}
		t.Attr = append(kept, extra...)
		b.WriteString(t.String())
	}
}

func splitFrontmatter(src []byte) (front, body []byte) {
	if !bytes.HasPrefix(src, []byte("---\n")) {
		return nil, src
	}
	end := bytes.Index(src[4:], []byte("\n---"))
	if end < 0 {
		return nil, src
	}
	rest := src[4+end+4:]
	if nl := bytes.IndexByte(rest, '\n'); nl >= 0 && len(bytes.TrimSpace(rest[:nl])) == 0 {
		return src[4 : 4+end], rest[nl+1:]
	}
	return nil, src
}

func renderMarkdown(src []byte, dir string, find func(string) string) (string, []Heading, error) {
	src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	front, body := splitFrontmatter(src)
	md := goldmark.New(
		goldmark.WithExtensions(extension.Linkify, extension.Strikethrough, extension.TaskList,
			extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignAttribute)), extension.Footnote, extension.CJK, &wikilink.Extender{Resolver: noteResolver{find}}),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
			parser.WithInlineParsers(util.Prioritized(mathInline{}, 150)),
			parser.WithBlockParsers(util.Prioritized(mathBlockParser{}, 690)),
			parser.WithASTTransformers(util.Prioritized(alerts{}, 500)),
		),
		goldmark.WithRendererOptions(html.WithUnsafe(), renderer.WithNodeRenderers(util.Prioritized(nodeHTML{}, 100))),
	)
	doc := md.Parser().Parse(text.NewReader(body), parser.WithContext(parser.NewContext(parser.WithIDs(headingIDs{}))))

	toc := []Heading{}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); ok && entering {
			id, _ := h.AttributeString("id")
			if b, ok := id.([]byte); ok {
				toc = append(toc, Heading{h.Level, plainText(h, body), "u-" + string(b)})
			}
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})

	var buf bytes.Buffer
	if len(front) > 0 {
		buf.WriteString(`<details class="front"><summary>プロパティ</summary><pre class="code"><code>` + snippetHTML(string(front), "yaml") + "</code></pre></details>\n")
	}
	if err := md.Renderer().Render(&buf, body, doc); err != nil {
		return "", nil, err
	}
	return relink(sanitizer.SanitizeReader(&buf).String(), dir), toc, nil
}

func plainText(n ast.Node, src []byte) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch t := c.(type) {
		case *ast.Text:
			b.Write(t.Segment.Value(src))
		case *ast.String:
			b.Write(t.Value)
		case *mathNode:
			b.Write(t.tex)
		default:
			b.WriteString(plainText(c, src))
		}
	}
	return b.String()
}
