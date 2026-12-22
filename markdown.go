package main

import (
	"bytes"
	stdhtml "html"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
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

type alerts struct{ ja bool }

func (a alerts) Transform(doc *ast.Document, r text.Reader, _ parser.Context) {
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
			if name := alertNames[kind]; name != "" {
				title = tr(a.ja, name)
			}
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
			w.WriteString(codeBlock(code, lang) + "\n")
		}
		return ast.WalkSkipChildren, nil
	})
}

func codeBlock(code, lang string) string {
	label := ""
	if lang != "" {
		label = ` data-lang="` + stdhtml.EscapeString(lang) + `"`
	}
	return `<div class="code"` + label + `><pre><code>` + snippetHTML(code, lang) + "</code></pre></div>"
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
			dest = (&url.URL{Path: slash(p)}).EscapedPath()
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
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^(code|chart|front|math( display)?|alert \w+|footnote[\w-]*|[cksnfta]|ins|del|ln)$`)).Globally()
	p.AllowAttrs("style").Matching(regexp.MustCompile(`^--h:\d{1,2}$`)).OnElements("span") // 折り返した続きの桁だけ
	p.AllowAttrs("data-title").OnElements("blockquote")
	p.AllowAttrs("data-lang").Matching(regexp.MustCompile(`^[\w+#.-]{1,20}$`)).OnElements("div")
	p.AllowAttrs("align").Globally()
	p.AllowAttrs("id").Matching(regexp.MustCompile(`^\S+$`)).Globally()
	p.AllowDataURIImages()
	p.AllowURLSchemes("http", "https", "mailto", "file", "data")
	if runtime.GOOS == "windows" { // C:/Users/… は、c という種類のURLに見える。localTarget がファイルとして読む
		for c := 'a'; c <= 'z'; c++ {
			p.AllowURLSchemes(string(c))
		}
	}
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
	if runtime.GOOS == "windows" {
		if p, err := url.PathUnescape(ref); err == nil && drive.MatchString("/"+filepath.ToSlash(p)) {
			ref = "file://" + (&url.URL{Path: "/" + filepath.ToSlash(p)}).EscapedPath()
		}
	}
	u, err := url.Parse(ref)
	if err != nil || (u.Scheme != "" && u.Scheme != "file") || u.Host != "" || u.Path == "" {
		return "", "", false
	}
	path, frag = unslash(u.Path), u.Fragment
	if m := lineSuffix.FindStringSubmatch(path); m != nil {
		path = strings.TrimSuffix(path, m[0])
		frag = "L" + m[1]
	}
	if !filepath.IsAbs(path) {
		path = in(dir, path)
	}
	return clean(path), frag, true
}

// links は文書の中の名前やパスを、実在するファイルに結び付ける。
type links struct {
	names Names
	dir   string                                 // 文書のあるフォルダ
	ja    bool                                   // 注意書きやプロパティの言語
	note  func(target string) string             // [[名前]] の行き先
	exist func(path string) (Kind, bool)         // 開いてよいファイルかと、その種類
	seen  map[string]struct{ path, frag string } // 同じ語を何度も調べない
}

// 「web/app.js」「main.go:42」のように、パスかファイル名と読める語だけを調べる
var pathLike = regexp.MustCompile(`^(~?/|\.{0,2}/|[A-Za-z]:/)?[\p{L}\p{N}_.@+-]+(/[\p{L}\p{N}_.@+-]+)*/?(:\d+){0,2}$`)

// locate は、文書のフォルダから上へたどりながらパスを探す。リポジトリの根から書いたパスも見つかる。
func (l *links) locate(text string) (path, frag string) {
	text = filepath.ToSlash(text)
	if len(text) < 3 || len(text) > 200 || !pathLike.MatchString(text) || (!strings.Contains(text, "/") && kindOf(strings.SplitN(text, ":", 2)[0]) == KOther) {
		return "", ""
	}
	if hit, ok := l.seen[text]; ok {
		return hit.path, hit.frag
	}
	ref := text
	if rest, ok := strings.CutPrefix(ref, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			ref = in(filepath.ToSlash(home), rest)
		}
	}
	abs := filepath.IsAbs(ref)
	for dir, i := l.dir, 0; i < 6; dir, i = dirOf(dir), i+1 {
		at := &url.URL{Path: ref}
		if abs {
			at.Path = slash(ref)
		}
		p, f, ok := localTarget(at.String(), dir)
		if !ok {
			break
		}
		if _, ok := l.exist(p); ok {
			path, frag = p, f
			break
		}
		if abs || isTop(dir) {
			break
		}
	}
	l.seen[text] = struct{ path, frag string }{path, frag}
	return path, frag
}

// relink はリンクと画像の行き先をこのアプリのURLに直し、IDに接頭辞を付けて画面側のIDと分ける。
// 幅のある表は包んで横に動かせるようにし、実在するファイルを指すコード片はリンクにする。
func (l *links) relink(src string) string {
	dir := l.dir
	inLink, inPre, inTable, inCode := 0, 0, 0, false
	z := xhtml.NewTokenizer(strings.NewReader(src))
	var b strings.Builder
	b.Grow(len(src) + len(src)/8)
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			return b.String()
		}
		if tt == xhtml.EndTagToken {
			raw := string(z.Raw())
			switch name, _ := z.TagName(); string(name) {
			case "a":
				inLink--
			case "pre":
				inPre--
			case "code":
				inCode = false
			case "table":
				if inTable--; inTable >= 0 {
					raw += "</div></div>"
				}
			}
			b.WriteString(raw)
			continue
		}
		if tt == xhtml.TextToken && inCode && inLink == 0 && inPre == 0 {
			raw := string(z.Raw())
			if p, frag := l.locate(stdhtml.UnescapeString(raw)); p != "" {
				raw = l.anchor(p, frag, "") + raw + "</a>"
			}
			b.WriteString(raw)
			continue
		}
		if tt != xhtml.StartTagToken && tt != xhtml.SelfClosingTagToken {
			b.Write(z.Raw())
			continue
		}
		t := z.Token()
		before, after := "", ""
		if tt == xhtml.StartTagToken {
			switch t.Data {
			case "a":
				inLink++
			case "pre":
				inPre++
			case "code":
				inCode = true
			case "table":
				inTable++
				before = `<div class="tbl"><div class="sc">`
			}
		}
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
					a.Val = l.names.link(p, frag)
					extra = append(extra, xhtml.Attribute{Key: "data-p", Val: p})
					if k, ok := l.exist(p); ok {
						extra = append(extra, xhtml.Attribute{Key: "data-k", Val: string(k)})
					}
				} else {
					extra = append(extra, xhtml.Attribute{Key: "target", Val: "_blank"}, xhtml.Attribute{Key: "rel", Val: "noopener noreferrer"})
				}
			case "src":
				if p, _, ok := localTarget(a.Val, dir); ok {
					a.Val = "/raw" + (&url.URL{Path: slash(p)}).EscapedPath()
					if _, ok := l.exist(p); ok && inLink == 0 && t.Data == "img" {
						before, after = l.anchor(p, "", ` class="pic"`), "</a>"
					}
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
		b.WriteString(before + t.String() + after)
	}
}

func (l *links) anchor(path, frag, attrs string) string {
	k, _ := l.exist(path)
	return `<a` + attrs + ` href="` + stdhtml.EscapeString(l.names.link(path, frag)) + `" data-p="` + stdhtml.EscapeString(path) + `" data-k="` + string(k) + `">`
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

// frontHTML は、文書の先頭の設定を「名前: 値」の表にする。入れ子を含むときは元の文字のまま畳む。
func frontHTML(front string, ja bool) string {
	var b strings.Builder
	key, vals := "", []string{}
	flush := func() {
		if key == "" {
			return
		}
		b.WriteString("<dt>" + stdhtml.EscapeString(key) + "</dt>")
		for _, v := range vals {
			if v = strings.Trim(strings.TrimSpace(v), `"'`); v != "" {
				b.WriteString("<dd>" + stdhtml.EscapeString(v) + "</dd>")
			}
		}
		key, vals = "", nil
	}
	for _, line := range strings.Split(front, "\n") {
		if strings.TrimSpace(line) == "" || line[0] == '#' {
			continue
		}
		if item, ok := strings.CutPrefix(strings.TrimSpace(line), "- "); ok && key != "" && !strings.Contains(item, ": ") {
			vals = append(vals, item)
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		v = strings.TrimSpace(v)
		if !ok || line[0] == ' ' || line[0] == '\t' || v == "|" || v == ">" || strings.HasPrefix(v, "{") {
			return `<details class="front"><summary>` + tr(ja, "プロパティ") + `</summary>` + codeBlock(front, "yaml") + "</details>"
		}
		flush()
		if key = strings.TrimSpace(k); strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
			vals = strings.Split(v[1:len(v)-1], ",")
		} else {
			vals = []string{v}
		}
	}
	flush()
	return `<dl class="front">` + b.String() + "</dl>"
}

func renderMarkdown(src []byte, l links) (string, []Heading, error) {
	l.seen = map[string]struct{ path, frag string }{}
	src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	front, body := splitFrontmatter(src)
	md := goldmark.New(
		goldmark.WithExtensions(extension.Linkify, extension.Strikethrough, extension.TaskList,
			extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignAttribute)), extension.Footnote, extension.CJK, &wikilink.Extender{Resolver: noteResolver{l.note}}),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
			parser.WithInlineParsers(util.Prioritized(mathInline{}, 150)),
			parser.WithBlockParsers(util.Prioritized(mathBlockParser{}, 690)),
			parser.WithASTTransformers(util.Prioritized(alerts{l.ja}, 500)),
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
		buf.WriteString(frontHTML(string(front), l.ja) + "\n")
	}
	if err := md.Renderer().Render(&buf, body, doc); err != nil {
		return "", nil, err
	}
	return l.relink(sanitizer.SanitizeReader(&buf).String()), toc, nil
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
