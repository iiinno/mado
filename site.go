package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// 公開して使う前提のサイトを、サーバーを立てずに、公開したときと同じ姿で開く。
// 「/assets/app.js」のように一番上から始まる指定は、次の3か所でサイトのフォルダへ向ける。
//
//	HTMLに書かれたもの            rewrite が、送る前に書き換える
//	スクリプトが後から作ったもの    web/shim.js が、読み込む直前に書き換える
//	CSSとモジュールの中のもの       fromSite が、届いた要求を送り直す

// topIndex は、index.html のあるフォルダを上へたどった先。dist/about/index.html なら dist になる。
func (s *Server) topIndex(dir string) string {
	for up := filepath.Dir(dir); !s.fence.isRoot(up) && isFile(up+"/index.html") && !needsBuild(up+"/index.html"); up = filepath.Dir(up) {
		dir = up
	}
	return dir
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// inScope は、範囲の中のファイルかフォルダを返す。リンクをたどった先も範囲の中にあることを確かめる。
func (s *Server) inScope(p, scope string) (*Node, error) {
	n, err := s.fence.Resolve(p)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(scope)
	if err != nil || !within(n.path, scope) || !within(n.real, real) {
		return nil, errOutside
	}
	if n.info.IsDir() {
		if index, err := s.fence.Resolve(n.path + "/index.html"); err == nil && strings.HasSuffix(p, "/") {
			return index, nil
		}
	}
	return n, nil
}

// findPart は「/assets/app.js」にあたるファイルを、dir から範囲の一番上まで順に探す。
// ビルド前のサイトは、一番上に置くファイルを public に分けている。/about は about.html のこともある。
func (s *Server) findPart(dir, ref, scope string) (*Node, error) {
	if within(ref, scope) { // PCの中の場所がそのまま書かれている
		if n, err := s.inScope(ref, scope); err == nil {
			return n, nil
		}
	}
	for d := dir; within(d, scope); d = filepath.Dir(d) {
		for _, p := range []string{d + ref, d + "/public" + ref, d + ref + ".html"} {
			if n, err := s.inScope(p, scope); err == nil {
				return n, nil
			}
		}
		if d == "/" {
			break
		}
	}
	return nil, fs.ErrNotExist
}

// nearPart は、そのままでは見つからなかった p を、.html を補うか、途中のフォルダの public の中で探す。
func (s *Server) nearPart(p, scope string) (*Node, error) {
	p = filepath.Clean(p)
	if n, err := s.inScope(p+".html", scope); err == nil {
		return n, nil
	}
	for d := filepath.Dir(p); within(d, scope) && d != "/"; d = filepath.Dir(d) {
		if n, err := s.inScope(d+"/public"+strings.TrimPrefix(p, d), scope); err == nil {
			return n, nil
		}
	}
	return nil, fs.ErrNotExist
}

// Site は、1つのHTMLを開いている間の「一番上」。
type Site struct {
	s                  *Server
	file, scope, token string
	root               string
	whole              bool // 部品の指定から、一番上のフォルダが決まった
	app                bool // 今のURLを見て中身を切り替えるサイト
}

var (
	partTag  = regexp.MustCompile(`(?is)<(?:script|link|img|source|video|audio|track|iframe|embed|object|image|use|input)\s(?:[^>"']|"[^"]*"|'[^']*')*>`)
	partAttr = regexp.MustCompile(`(?i)(\s(?:src|href|poster|data)=["']?)(?:file://)?(/[^/"'\s>][^"'\s>]*)`)
	setAttr  = regexp.MustCompile(`(?i)\s(?:image)?srcset=(?:"[^"]*"|'[^']*')`)
	setItem  = regexp.MustCompile(`(["',]\s*)(/[^/\s"',][^\s"',]*)`)
	textRef  = regexp.MustCompile(`(?i)(url\(\s*["']?|@import\s+["']|\b(?:from|import)\s*\(?\s*["']|;\s*url=)(/[^/"')\s][^"')\s]*|/)(["')\s])`)
	appTag   = regexp.MustCompile(`(?i)<script\s[^>]*type=["']?module["']?[^>]*\ssrc=|<script\s[^>]*src=[^>]*\stype=["']?module`)
	baseTag  = regexp.MustCompile(`(?i)<base\s`)
)

func (s *Server) openSite(file, scope, token string, src []byte) *Site {
	t := &Site{s: s, file: file, scope: scope, token: token}
	dir := filepath.Dir(file)
	if !within(dir, scope) { // ホーム直下のHTML。範囲は自分だけ
		t.root = dir
		return t
	}
	// 部品がいちばん多く見つかるフォルダを、一番上とみなす。
	found := map[string]int{}
	for _, m := range partAttr.FindAllSubmatch(src, 60) {
		ref, _, ok := splitRef(string(m[2]))
		if !ok {
			continue
		}
		for d := dir; within(d, scope) && d != "/"; d = filepath.Dir(d) {
			if isFile(d+ref) || isFile(d+"/public"+ref) {
				if found[d]++; t.root == "" || found[d] > found[t.root] {
					t.root = d
				}
			}
		}
	}
	if t.root == "" {
		if t.root = s.topIndex(dir); !within(t.root, scope) {
			t.root = scope
		}
	}
	t.whole = len(found) > 0
	t.app = strings.HasSuffix(file, "/index.html") && appTag.Match(src) && !baseTag.Match(src)
	return t
}

func splitRef(raw string) (path, tail string, ok bool) {
	raw = html.UnescapeString(raw)
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw, tail = raw[:i], raw[i:]
	}
	path, err := url.PathUnescape(raw)
	return path, tail, err == nil
}

// to は、一番上から始まる指定を、このサイトのフォルダの中を指すURLに変える。
func (t *Site) to(raw string) string {
	ref, tail, ok := splitRef(raw)
	if !ok || strings.HasPrefix(ref, "/view/") {
		return raw
	}
	p := t.root + ref
	if _, err := os.Stat(p); err != nil {
		if n, err := t.s.findPart(filepath.Dir(t.file), ref, t.scope); err == nil {
			p = n.path
		}
	}
	return html.EscapeString(t.token + escape(p) + tail)
}

func (t *Site) rewrite(src []byte) []byte {
	swap := func(re *regexp.Regexp) func([]byte) []byte {
		return func(b []byte) []byte {
			return re.ReplaceAllFunc(b, func(m []byte) []byte {
				g := re.FindSubmatch(m)
				out := append(append([]byte{}, g[1]...), t.to(string(g[2]))...)
				if len(g) > 3 {
					out = append(out, g[3]...)
				}
				return out
			})
		}
	}
	src = partTag.ReplaceAllFunc(src, func(tag []byte) []byte {
		return setAttr.ReplaceAllFunc(swap(partAttr)(tag), swap(setItem))
	})
	return swap(textRef)(src)
}

// shim は、ページの先頭で最初に動かすスクリプト。
func quietMark(quiet bool) string {
	if quiet {
		return " data-quiet"
	}
	return ""
}

// quiet は、撮影のために開いたとき。前に残したものを読まず、何も残さない
func (t *Site) shim(quiet bool) []byte {
	js, err := fs.ReadFile(t.s.web, "shim.js")
	if err != nil {
		return nil
	}
	at, more := "", ""
	if rel, ok := under(t.root, filepath.Dir(t.file)); t.app && ok {
		at = strings.TrimSuffix("/"+escape(rel), "/") + "/"
		more = fmt.Sprintf(`<base href="%s">`, html.EscapeString(t.token+escape(t.root)+at))
	}
	kept := "{}"
	if !quiet {
		if v, err := t.s.keep.read(t.home()); err != nil {
			log.Print(err)
		} else if b, err := json.Marshal(v.Set); err == nil {
			kept = string(b)
		}
	}
	return fmt.Appendf(nil, `<script data-root="%s" data-at="%s" data-kept="%s"%s>%s</script>%s`, html.EscapeString(t.token+escape(t.root)), html.EscapeString(at), html.EscapeString(kept), quietMark(quiet), bytes.TrimSpace(js), more)
}

// sitePart は、開いているサイトのCSSとモジュールが、一番上から始まる指定で読みに来たときに、読みに来た側の場所を返す。
// 正しいサイトかどうかは、fromSite が場所に入っている署名で確かめる。
func sitePart(r *http.Request) (string, bool) {
	from, err := url.Parse(r.Header.Get("Referer"))
	if err != nil || strings.HasPrefix(r.URL.Path, "/view/") {
		return "", false
	}
	return from.Path, strings.HasPrefix(from.Path, "/view/")
}

// fromSite は、その要求をサイトのフォルダへ送り直す。
func (s *Server) fromSite(w http.ResponseWriter, r *http.Request, from string) {
	token, scope, file, ok := s.readToken(from)
	if !ok {
		http.Error(w, tr(reqJa(r), "リンクが無効です"), http.StatusForbidden)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	n, err := s.findPart(filepath.Dir(file), r.URL.Path, scope)
	if err != nil {
		fail(w, r, err)
		return
	}
	to := token + escape(n.path)
	if r.URL.RawQuery != "" {
		to += "?" + r.URL.RawQuery
	}
	w.Header().Set("Referrer-Policy", "same-origin")
	http.Redirect(w, r, to, http.StatusTemporaryRedirect)
}

// ---- ビルドが要るサイト ----

var rawScript = regexp.MustCompile(`(?i)<script\s[^>]*src=["']?[^"'\s>]+\.(?:tsx?|jsx|vue|svelte)["'\s>?]`)

// needsBuild は先頭だけを読む。更新の見張りが毎秒呼ぶ。
func needsBuild(page string) bool {
	f, err := os.Open(page)
	if err != nil {
		return false
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 32<<10))
	return rawScript.Match(b)
}

var outDirs = strings.Fields("dist build out _site public site www docs")

// pageOf は、フォルダをサイトとして開くときの入り口を返す。ビルド前のものしかなければ raw が真になる。
func (s *Server) pageOf(dir string) (page string, raw bool) {
	if s.fence.isRoot(dir) {
		return "", false
	}
	if p := dir + "/index.html"; isFile(p) {
		if !needsBuild(p) {
			return p, false
		}
		page, raw = p, true
	}
	for _, d := range outDirs {
		if p := dir + "/" + d + "/index.html"; isFile(p) && !needsBuild(p) {
			return p, false
		}
	}
	return page, raw
}

// sitePage は、HTMLを開くときに実際に見せるページを返す。ビルド前のHTMLなら、隣にあるビルド済みのものを選ぶ。
func (s *Server) sitePage(n *Node, ja bool) (page *Node, note string) {
	if !needsBuild(n.real) {
		return n, ""
	}
	if p, raw := s.pageOf(filepath.Dir(n.path)); p != "" && !raw {
		if built, err := s.fence.Resolve(p); err == nil {
			rel, _ := under(filepath.Dir(n.path), p)
			return built, trf(ja, "ビルド済みの %s を表示しています", rel)
		}
	}
	return nil, tr(ja, "このHTMLはビルド前のもので、そのままではブラウザで動きません。PCで npm run build などを実行すると、できたページをここに表示します。")
}

// ---- 部品の更新 ----

// Parts は、開いているサイトが読んだ部品を覚え、どれかが書き換わるたびに番号を進める。
type Parts struct {
	mu  sync.Mutex
	use map[string]map[string]string // 範囲 → ファイル → 読んだときの版
	rev map[string]int
}

const maxParts = 400

func (p *Parts) used(scope string, n *Node) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.use == nil || len(p.use) > 40 {
		p.use, p.rev = map[string]map[string]string{}, map[string]int{}
	}
	m := p.use[scope]
	if m == nil {
		m = map[string]string{}
		p.use[scope] = m
	}
	if _, ok := m[n.real]; ok || len(m) < maxParts {
		m[n.real] = fileVersion(n.info)
	}
}

func (p *Parts) version(scope string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	changed := false
	for path, was := range p.use[scope] {
		// 書き直している最中は、一瞬だけ消えることがある。戻ってきたときに数える
		if info, err := os.Stat(path); err == nil {
			if now := fileVersion(info); now != was {
				p.use[scope][path], changed = now, true
			}
		}
	}
	if changed {
		p.rev[scope]++
	}
	return p.rev[scope]
}
