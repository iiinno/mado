package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := realPath(clean(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// setup は、秘密のファイルや外へのリンクを含む小さなホームと、本番と同じ組み立てのサーバーを作る。
func setup(t *testing.T) (home string, srv *Server, h http.Handler) {
	t.Helper()
	home, outside := tempDir(t), tempDir(t)
	write(t, outside+"/passwd", "外のファイル")
	write(t, home+"/.ssh/id_ed25519", "鍵")
	write(t, home+"/.config/app/token.txt", "設定")
	write(t, home+"/.t3/scratch/a.md", "# 作業")
	write(t, home+"/.t3/userdata/state.sqlite", "db")
	write(t, home+"/p/.env", "KEY=1")
	write(t, home+"/p/.env.example", "KEY=")
	write(t, home+"/p/note.md", "# 題\n\n<script>alert(1)</script><a href=\"javascript:alert(1)\" data-act=\"pin\" class=\"web\">x</a>\n\n[次](sub/b.go:12) ![絵](i.png)")
	write(t, home+"/p/page.html", `<!doctype html><html><head></head><body><script src="/app.js"></script></body></html>`)
	write(t, home+"/p/app.js", "1")
	write(t, home+"/other/secret-plan.md", "別のフォルダ")
	write(t, home+"/top.html", "<p>top</p>")
	write(t, home+"/top.txt", "ホーム直下")
	for link, to := range map[string]string{"/p/ssh": home + "/.ssh", "/p/out": outside, "/p/ok": home + "/other", "/p/app2.js": home + "/other/secret-plan.md"} {
		if err := os.Symlink(to, home+link); err != nil {
			t.Fatal(err)
		}
	}
	f := &Fence{home: home, roots: []string{home}, hidden: []string{home + "/.t3/scratch"}, blocks: []string{home + "/data"}}
	srv = &Server{desk: newDesk(f, Names{home, home + "/p"}, home+"/data/desk.json"), keep: &Keeper{dir: home + "/data/kept"}, servers: newServers(f, []int{8601, 8602}, home+"/servers.json", func() ([]Port, error) { return nil, nil }), fence: f, names: Names{home, home + "/p"}, index: newIndex(f, []string{home, home + "/.t3/scratch"}, []string{"node_modules"}, home+"/p"), key: make([]byte, 32), data: home + "/data", thumbs: make(chan struct{}, 1)}
	web, _ := fs.Sub(embedded, "web")
	if err := srv.prepareWeb(web); err != nil {
		t.Fatal(err)
	}
	return home, srv, srv.Handler()
}

func get(h http.Handler, target string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", target, nil)
	r.Host = "pc:1"
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestNames(t *testing.T) {
	n := Names{"/home/u", "/home/u/開発"}
	for _, c := range []struct {
		path string
		line int
		url  string
	}{
		{"/home/u/開発/mado/web/app.js", 300, "/mado/web/app.js:300"},
		{"/home/u/開発/mado", 0, "/mado"},
		{"/home/u/開発", 0, "/~/%E9%96%8B%E7%99%BA"},
		{"/home/u", 0, "/~"},
		{"/home/u/メモ 1.md", 0, "/~/%E3%83%A1%E3%83%A2%201.md"},
		{"/home/u/開発/api/x.go", 2, "/~/%E9%96%8B%E7%99%BA/api/x.go:2"}, // サーバーが使う名前と重なる
		{"/home/user2/a", 0, "/f/home/user2/a"},
		{"/tmp/log:12", 0, "/f/tmp/log%3A12"},
		{"/tmp/log:12", 7, "/f/tmp/log%3A12:7"},
	} {
		if got := n.URL(c.path, c.line); got != c.url {
			t.Errorf("URL(%q) = %q, 期待 %q", c.path, got, c.url)
		}
		if p, l := n.Path(c.url); p != c.path || l != c.line {
			t.Errorf("Path(%q) = %q, %d", c.url, p, l)
		}
	}
	if p, _ := n.Path("/api/home"); p != "" {
		t.Errorf("サーバーの口をファイルとして読んだ: %q", p)
	}
	if p, _ := (Names{home: "/home/u"}).Path("/mado"); p != "" {
		t.Errorf("projects がないのに解決した: %q", p)
	}
}

// AIのアプリは、.wav や .png で終わるURLを自分で再生しようとする。リンクは / で終え、中身を読みに来たら中身を返す。
func TestMediaLinks(t *testing.T) {
	home, srv, h := setup(t)
	for name, tail := range map[string]string{"声 1.wav": "/", "a.mp4": "/", "i2.png": "/", "表.csv": "/", "b.aiff": "/", "note.md": "", "app.js:1": "", "LICENSE": ""} {
		if file, _, _ := strings.Cut(name, ":"); file != "note.md" && file != "app.js" {
			write(t, home+"/p/"+file, "RIFF")
		}
		_, u, err := linkTo(home+"/p/"+name, srv.fence, srv.names, srv.servers)
		if err != nil || strings.HasSuffix(u, "/") != (tail != "") {
			t.Errorf("%s → %q, %v", name, u, err)
		}
		if p, _ := srv.names.Path(u); p != home+"/p/"+strings.TrimSuffix(name, ":1") {
			t.Errorf("%q を開くと %q になる", u, p)
		}
	}
	const wav = "/%E5%A3%B0%201.wav"
	if w := get(h, wav, "Sec-Fetch-Mode", "navigate"); !strings.Contains(w.Body.String(), "<html") {
		t.Error("リンクを押したのに、画面が出ない")
	}
	if w := get(h, wav, "Range", "bytes=1-2"); w.Code != 206 || w.Body.String() != "IF" || !strings.HasPrefix(w.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("中身を読めない: %d %q", w.Code, w.Body.String())
	}
	if w := get(h, "/note.md"); !strings.Contains(w.Body.String(), "<html") {
		t.Error("文書のURLで、画面が出ない")
	}
}

func TestPasted(t *testing.T) {
	home, srv, _ := setup(t)
	for q, line := range map[string]int{
		home + "/p/app.js:1": 1, "~/p/app.js": 0, "app.js:1": 1, "https://pc:1/app.js:1": 1, "https://pc:1/~/p/app.js": 0,
		"https://pc:1/f" + slash(home) + "/p/app.js#L1": 1, "file://" + slash(home) + "/p/app.js": 0,
	} {
		if n, l := srv.pastedPath(q); n == nil || n.path != home+"/p/app.js" || l != line {
			t.Errorf("%q → %+v, %d", q, n, l)
		}
	}
	for _, q := range []string{"", "https://pc:1/.env", "https://pc:1/~/.ssh/id_ed25519", "../.ssh/id_ed25519"} {
		if n, _ := srv.pastedPath(q); n != nil && n.path != home+"/p" {
			t.Errorf("%q が開いた: %s", q, n.path)
		}
	}
}

func TestFence(t *testing.T) {
	home, s, h := setup(t)
	for p, want := range map[string]error{
		"/p/note.md": nil, "/p/.env.example": nil, "/.t3/scratch/a.md": nil, "/.t3": nil, "/p/ok/secret-plan.md": nil,
		"/.ssh/id_ed25519": errSecret, "/.config/app/token.txt": errSecret, "/p/.env": errSecret, "/.t3/userdata/state.sqlite": errSecret,
		"/p/ssh/id_ed25519": errSecret, "/p/ssh": errSecret, "/data/key": errSecret,
		"/p/out/passwd": errOutside, "/../../etc/passwd": errOutside, "/none.md": fs.ErrNotExist,
	} {
		if _, err := s.fence.Resolve(home + p); !errors.Is(err, want) {
			t.Errorf("%s: %v、期待は %v", p, err, want)
		}
		if want == nil || errors.Is(want, fs.ErrNotExist) {
			continue
		}
		// どの入り口からも同じように断る。
		for _, u := range []string{"/raw" + slash(home) + p, "/api/doc?p=" + url.QueryEscape(home+p), "/api/chunk?p=" + url.QueryEscape(home+p), "/thumb?p=" + url.QueryEscape(home+p), "/api/watch?p=" + url.QueryEscape(home+p)} {
			if w := get(h, u); w.Code == 200 {
				t.Errorf("%s が %d を返した", u, w.Code)
			}
		}
	}
	if got := s.index.Since(time.Now()).Search("id_ed25519", ""); len(got) > 0 {
		t.Errorf("検索に秘密のファイルが出た: %+v", got)
	}
	if body := get(h, "/api/doc?p="+url.QueryEscape(home)).Body.String(); strings.Contains(body, ".ssh") {
		t.Error("一覧に .ssh が出た")
	}
}

func TestMarkdownIsSafe(t *testing.T) {
	home, _, h := setup(t)
	body := get(h, "/api/doc?p="+url.QueryEscape(home+"/p/note.md")).Body.String()
	for _, bad := range []string{"<script", "javascript:", "data-act", `class=\"web`} {
		if strings.Contains(body, bad) {
			t.Errorf("%q が残った: %s", bad, body)
		}
	}
	for _, good := range []string{"/sub/b.go:12", "/raw" + slash(home) + "/p/i.png"} {
		if !strings.Contains(body, good) {
			t.Errorf("%q がない: %s", good, body)
		}
	}
}

// 文書の中のパスは、実在して開けるものだけがリンクになる
func TestMarkdownPaths(t *testing.T) {
	home, _, h := setup(t)
	doc := "---\ntitle: 見本\ntags: [a, b]\n---\n`sub/b.go:12` `p/sub/b.go` `sub/none.go` `.ssh/id_ed25519` ` a b `\n\n```go\nsub/b.go\n```\n\n[済み `sub/b.go`](sub/b.go)\n\n|a|\n|-|\n|1|\n"
	write(t, home+"/p/sub/b.go", "package b")
	write(t, home+"/p/paths.md", doc)
	var d struct{ HTML string }
	if err := json.Unmarshal(get(h, "/api/doc?p="+url.QueryEscape(home+"/p/paths.md")).Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	link := `<a href="/sub/b.go`
	for _, good := range []string{link + `:12"`, link + `"`, "<dt>tags</dt><dd>a</dd><dd>b</dd>", `<div class="tbl"><div class="sc"><table>`, `<div class="code" data-lang="go">`, `<pre><code><span class="ln">`} {
		if !strings.Contains(d.HTML, good) {
			t.Errorf("%q がない: %s", good, d.HTML)
		}
	}
	if n := strings.Count(d.HTML, "<a "); n != 3 {
		t.Errorf("リンクが%d個ある。3個のはず: %s", n, d.HTML)
	}
}

func TestViewScope(t *testing.T) {
	home, s, h := setup(t)
	n, _ := s.fence.Resolve(home + "/p/page.html")
	page := s.viewURL(n)
	w := get(h, page)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Security-Policy"), "sandbox ") || strings.Contains(w.Header().Get("Content-Security-Policy"), "same-origin") {
		t.Fatalf("隔離されていない: %d %v", w.Code, w.Header())
	}
	if !strings.Contains(w.Body.String(), `<script src="`+strings.TrimSuffix(page, "page.html")+`app.js">`) {
		t.Error("一番上から始まる指定が隣のファイルに向いていない")
	}
	prefix := strings.TrimSuffix(page, escape(slash(home+"/p/page.html")))
	for p, want := range map[string]int{"/p/app.js": 200, "/other/secret-plan.md": 403, "/p/ok/secret-plan.md": 403, "/p/app2.js": 403, "/p/.env": 403, "/top.html": 403} {
		if w := get(h, prefix+slash(home)+p); w.Code != want {
			t.Errorf("%s: %d、期待は %d", p, w.Code, want)
		}
	}
	write(t, home+"/p/proj/review/page.html", `<img src="../shots/a.png">`)
	write(t, home+"/p/proj/shots/a.png", "")
	n, _ = s.fence.Resolve(home + "/p/proj/review/page.html")
	prefix = strings.TrimSuffix(s.viewURL(n), "/review/page.html")
	if a, b := get(h, prefix+"/shots/a.png").Code, get(h, strings.TrimSuffix(prefix, "proj")+"app.js").Code; a != 200 || b != 403 {
		t.Errorf("プロジェクトの中は %d、外は %d", a, b)
	}
	prefix = strings.TrimSuffix(page, escape(slash(home+"/p/page.html")))
	if w := get(h, "/view/AAAA"+prefix[10:]+slash(home)+"/p/app.js"); w.Code != 403 {
		t.Errorf("署名が違うのに %d", w.Code)
	}
	top, _ := s.fence.Resolve(home + "/top.html")
	if w := get(h, strings.TrimSuffix(s.viewURL(top), "top.html")+"top.txt"); w.Code != 403 {
		t.Errorf("ホーム直下のHTMLが隣のファイルを読めた: %d", w.Code)
	}
}

// 公開して使う前提のサイトを、サーバーを立てたときと同じように開けるか。
func TestSite(t *testing.T) {
	home, _, h := setup(t)
	web := home + "/other/web"
	about := `<!doctype html><html><head><link rel="stylesheet" href="/css/a.css?v=1"><style>b{background:url(/img/b.png)}</style><meta http-equiv="refresh" content="9; url=/about/">` +
		`<script type="module" src="/js/m.js"></script></head><body><a href="/about">x</a><img srcset="/img/b.png 1x, /img/c.png 2x"><script>import("/js/n.js")</script></body></html>`
	for p, body := range map[string]string{"/dist/index.html": about, "/dist/about/index.html": about, "/dist/css/a.css": "", "/dist/js/m.js": "", "/dist/js/n.js": "", "/dist/img/b.png": "", "/dist/img/c.png": "", "/dist/plain.html": "x",
		"/index.html": `<script type="module" src="/src/main.tsx"></script>`, "/src/main.tsx": "", "/public/icon.svg": "<svg/>", "/raw/index.html": `<script type="module" src="./main.tsx"></script>`} {
		write(t, web+p, body)
	}
	doc := func(p string) (d Doc) {
		if err := json.Unmarshal(get(h, "/api/doc?p="+url.QueryEscape(web+p)).Body.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := doc("/dist/about/index.html")
	if !strings.HasSuffix(d.Site, escape(slash(web+"/dist"))) {
		t.Fatalf("一番上が dist ではない: %s", d.Site)
	}
	body := get(h, d.View).Body.String()
	for _, want := range []string{`href="` + d.Site + `/css/a.css?v=1"`, `url(` + d.Site + `/img/b.png)`, `url=` + d.Site + `/about/"`, `src="` + d.Site + `/js/m.js"`, `<a href="/about">`,
		`srcset="` + d.Site + `/img/b.png 1x, ` + d.Site + `/img/c.png 2x"`, `import("` + d.Site + `/js/n.js")`, `data-at="/about/"`, `<base href="` + d.Site + `/about/">`} {
		if !strings.Contains(body, want) {
			t.Errorf("%s がない", want)
		}
	}
	for path, want := range map[string]string{"/about": d.Site + "/about/", "/about/": "", "/plain": "", "/no": "404"} {
		w := get(h, d.Site+path)
		if got := w.Header().Get("Location"); got != strings.TrimPrefix(want, "404") || (want == "404") != (w.Code == 404) {
			t.Errorf("%s: %d %s", path, w.Code, got)
		}
	}
	// CSSとモジュールの中の指定は、読みに来た側の場所を手がかりに送り直す
	from := func(path, ref string) *httptest.ResponseRecorder { return get(h, path, "Referer", "http://pc:1"+ref) }
	if w := from("/img/b.png?x=1", d.Site+"/css/a.css"); w.Code != 307 || w.Header().Get("Location") != d.Site+"/img/b.png?x=1" {
		t.Errorf("CSSの中の指定: %d %v", w.Code, w.Header())
	}
	if w := from("/.env", d.Site+"/css/a.css"); w.Code != 404 {
		t.Errorf("範囲の外か秘密のファイルへ送った: %d", w.Code)
	}
	if w := from("/img/b.png", "/view/AAAA"+d.Site[10:]+"/css/a.css"); w.Code != 403 {
		t.Errorf("署名が違うのに %d", w.Code)
	}
	if w := get(h, "/api/home", "Referer", "http://pc:1"+d.Site+"/css/a.css"); w.Code != 404 {
		t.Errorf("サイトから mado の中身を読めた: %d", w.Code)
	}
	// ビルド前のHTMLは、ビルド済みのものへ。なければ理由を示す
	if d := doc("/index.html"); !strings.HasSuffix(d.View, "/dist/index.html") || d.Note == "" {
		t.Errorf("ビルド済みを選んでいない: %+v", d)
	}
	if d := doc("/raw/index.html"); d.View != "" || d.Note == "" {
		t.Errorf("動かないHTMLを開いた: %+v", d)
	}
	if d := doc(""); d.Page != web+"/dist/index.html" {
		t.Errorf("フォルダの入り口: %q", d.Page)
	}
	if w := get(h, strings.TrimSuffix(d.Site, "dist")+"index.html"); w.Code != 403 {
		t.Errorf("範囲の外を読めた: %d", w.Code)
	}

	// 読んだ部品が変わったときだけ、版が進む
	v := doc("/dist/about/index.html").Version
	get(h, d.Site+"/css/a.css")
	if now := doc("/dist/about/index.html").Version; now != v {
		t.Error("読んだだけで版が変わった")
	}
	write(t, web+"/dist/css/a.css", "b{}")
	if now := doc("/dist/about/index.html").Version; now == v {
		t.Error("部品の変更に気づかない")
	}
}

func TestAccess(t *testing.T) {
	_, _, inner := setup(t)
	devices := map[string]*Device{"100.0.0.1": {Name: "phone"}, "100.0.0.2": {Name: "vps"}}
	a := &Access{hosts: []string{"pc:1"}, devices: []string{"phone"}, cache: map[string]cached{}, lookup: func(_ context.Context, ip string) (*Device, error) {
		if d := devices[ip]; d != nil {
			return d, nil
		}
		return nil, errors.New("不明")
	}}
	h := a.Wrap(inner)
	for name, c := range map[string]struct {
		header []string
		want   int
	}{
		"スマホ":        {[]string{"X-Forwarded-For", "100.0.0.1"}, 200},
		"別の端末":       {[]string{"X-Forwarded-For", "100.0.0.2"}, 403},
		"知らない接続元":    {[]string{"X-Forwarded-For", "100.0.0.1, 100.0.0.9"}, 403},
		"インターネット経由":  {[]string{"X-Forwarded-For", "100.0.0.1", "Tailscale-Funnel-Request", "?1"}, 403},
		"他サイトからの読込み": {[]string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "no-cors"}, 403},
		"リンクで開く":     {[]string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate"}, 200},
	} {
		if w := get(h, "/", c.header...); w.Code != c.want {
			t.Errorf("%s: %d、期待は %d", name, w.Code, c.want)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Host = "evil.example"
	w := httptest.NewRecorder()
	if h.ServeHTTP(w, r); w.Code == 200 {
		t.Error("知らないホスト名を受け付けた")
	}
	// 既定(端末の指定なし)では、自分のスマホとこのPCだけを許す。
	var self tsStatus
	self.Self.DNSName, self.Self.UserID = "pc.example.ts.net.", 7
	d := &Access{}
	for _, c := range []struct {
		d    Device
		want bool
	}{
		{Device{Name: "pixel", OS: "android", User: 7}, true}, {Device{Name: "pc", OS: "linux", User: 7}, true},
		{Device{Name: "vps", OS: "linux", User: 7}, false}, {Device{Name: "x", OS: "android", User: 8}, false}, {Device{Name: "y", OS: "android", User: 7, Tags: []string{"tag:a"}}, false},
	} {
		if d.permits(&c.d, &self) != c.want {
			t.Errorf("%+v の判定が違う", c.d)
		}
	}
}

func TestRangeAndChunks(t *testing.T) {
	home, _, h := setup(t)
	var b strings.Builder
	for i := range 60000 {
		b.WriteString(strings.Repeat("あ", i%7) + "行\n")
	}
	write(t, home+"/p/big.txt", b.String())
	w := get(h, "/raw"+slash(home)+"/p/big.txt", "Range", "bytes=10-19")
	if got, _ := io.ReadAll(w.Body); w.Code != 206 || string(got) != b.String()[10:20] {
		t.Errorf("Range が効いていない: %d", w.Code)
	}
	n := &Node{real: home + "/p/big.txt"}
	n.info, _ = os.Stat(n.real)
	size := n.info.Size()
	// 前から順に読んでも、後ろから順に読んでも、全体が欠けずにつながる。
	lines := 0
	for at := int64(0); at < size; {
		c, err := readChunk(n, at, size)
		if err != nil || c.From != at || c.To <= at {
			t.Fatalf("%d から読めない: %+v %v", at, c, err)
		}
		lines += strings.Count(c.HTML, `class="l"`)
		at = c.To
	}
	back := 0
	for end := size; end > 0; {
		c, err := readChunk(n, -1, end)
		if err != nil || c.To != end || c.From >= end {
			t.Fatalf("%d の手前を読めない: %+v %v", end, c, err)
		}
		back += strings.Count(c.HTML, `class="l"`)
		end = c.From
	}
	if lines != 60000 || back != 60000 {
		t.Errorf("行数が %d と %d、期待は 60000", lines, back)
	}
}

func TestDecodeText(t *testing.T) {
	raw, err := os.ReadFile("testdata/sjis.csv")
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := decodeText(raw); !ok || !strings.HasPrefix(s, "商品,価格") {
		t.Errorf("Shift_JIS を読めない: %q", s)
	}
	if _, ok := decodeText([]byte("PK\x03\x04\x00\x00")); ok {
		t.Error("バイナリを文字とみなした")
	}
	if s, _ := decodeText([]byte("途中で切れたあ")[:20]); !strings.HasPrefix(s, "途中で切れた") {
		t.Errorf("途切れたUTF-8を読めない: %q", s)
	}
}

// serverPage は、開発サーバーの代わりになるサーバーを、home/p で起動したものとして登録する。
func serverPage(t *testing.T, home string, s *Server, h http.HandlerFunc) int {
	t.Helper()
	up := httptest.NewServer(h)
	t.Cleanup(up.Close)
	addr := strings.TrimPrefix(up.URL, "http://")
	port, _ := strconv.Atoi(addr[strings.LastIndex(addr, ":")+1:])
	old := s.servers.ask
	s.servers.ask = func() ([]Port, error) {
		all, err := old()
		return append(all, Port{Port: port, Addr: addr, Dir: home + "/p", ID: addr}), err
	}
	return port
}

func TestServerReach(t *testing.T) {
	home, s, h := setup(t)
	port := serverPage(t, home, s, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<title>店 &amp; 本</title>")
	})
	old := s.servers.ask
	s.servers.ask = func() ([]Port, error) {
		all, err := old()
		return append(all, Port{Port: 3773, Addr: "127.0.0.1:1", Dir: home, ID: "a"}, Port{Port: 9000, Addr: "127.0.0.1:1", Dir: home + "/.ssh", ID: "b"}, Port{Port: 9001, Addr: "127.0.0.1:1", Dir: "/usr", ID: "c"}), err
	}
	if got := s.servers.List(time.Second); len(got) != 1 || got[0].Port != port || got[0].Title != "店 & 本" {
		t.Errorf("一覧: %+v", got)
	}
	// ホームで起動した常駐アプリ、隠すフォルダ、範囲の外で起動したものには、つながない
	for _, p := range []int{3773, 9000, 9001, 22} {
		if w := get(h, "/api/server?port="+strconv.Itoa(p)); w.Code != 404 {
			t.Errorf("%d が開いた: %d", p, w.Code)
		}
		if w := gated(h, "GET", sidePath+strconv.Itoa(p)+"/"); w.Code == 200 {
			t.Errorf("%d に窓口から届いた", p)
		}
	}
	w := get(h, "/api/server?port="+strconv.Itoa(port), "X-Forwarded-Proto", "https")
	if !strings.Contains(w.Body.String(), `"at":"https://pc:8601"`) {
		t.Errorf("窓口: %s", w.Body)
	}
	// 開き直しても同じ窓口を使い、起動し直しても覚えている
	if g, _ := s.servers.gate(port); g != 8601 {
		t.Errorf("窓口が変わった: %d", g)
	}
	if again := newServers(s.fence, s.servers.gates, s.servers.file, s.servers.ask); again.behind(8601) != port {
		t.Error("窓口の割り当てを忘れた")
	}
}

func gated(h http.Handler, method, path string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Host = "pc:8601"
	r.Header.Set("X-Forwarded-Proto", "https")
	for i := 0; i < len(header); i += 2 {
		r.Header.Add(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestGate(t *testing.T) {
	home, s, h := setup(t)
	var seen http.Header
	var host string
	port := 0
	port = serverPage(t, home, s, func(w http.ResponseWriter, r *http.Request) {
		seen, host = r.Header.Clone(), r.Host
		local := "http://localhost:" + strconv.Itoa(port)
		w.Header().Set("Access-Control-Allow-Origin", local)
		w.Header().Add("Set-Cookie", "sid=1; Domain=localhost; Path=/api; HttpOnly; SameSite=Lax")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Clear-Site-Data", `"cookies"`)
		switch r.URL.Path {
		case "/go":
			http.Redirect(w, r, local+"/next?x=1", http.StatusFound)
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<!doctype html><html><head class="a"><script src="http://localho`)
			w.(http.Flusher).Flush()
			io.WriteString(w, fmt.Sprintf(`st:%d/app.js"></script></head><p>%s</p>`, port, local))
		case "/part":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<p>部分</p>")
		}
	})
	if _, err := s.servers.gate(port); err != nil {
		t.Fatal(err)
	}
	mark := cookieMark(port)
	w := gated(h, "POST", "/go", "Origin", "https://pc:8601", "Referer", "https://pc:8601/cart?x=1", "Tailscale-User-Login", "me@example.com", "Cookie", "t3_session=himitsu; "+mark+"sid=1; m1.other=2")
	local := "http://localhost:" + strconv.Itoa(port)
	if host != strings.TrimPrefix(local, "http://") || seen.Get("Origin") != local || seen.Get("Referer") != local+"/cart?x=1" {
		t.Errorf("localhost として届いていない: %s %v", host, seen)
	}
	if seen.Get("Cookie") != "sid=1" || seen.Get("Tailscale-User-Login") != "" {
		t.Errorf("ほかのアプリのクッキーか、利用者の名前が渡った: %v", seen)
	}
	if got := w.Header().Get("Location"); got != "https://pc:8601/next?x=1" {
		t.Errorf("Location: %s", got)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "https://pc:8601" || w.Header().Get("X-Frame-Options") != "" || w.Header().Get("Clear-Site-Data") != "" {
		t.Errorf("帰りのヘッダー: %v", w.Header())
	}
	if got := w.Header().Get("Set-Cookie"); got != mark+"sid=1; HttpOnly; SameSite=Lax; Path=/; Secure" {
		t.Errorf("Set-Cookie: %s", got)
	}
	// 画面には部品を足し、途中で切れたURLも直す。文の中の文字は変えない
	body := gated(h, "GET", "/page", "Sec-Fetch-Dest", "iframe").Body.String()
	if !strings.HasPrefix(body, `<!doctype html><html><head class="a"><script data-port="`) || !strings.Contains(body, `src="https://pc:8601/app.js"`) || !strings.Contains(body, "<p>"+local+"</p>") {
		t.Errorf("画面: %.200s … %s", body, body[max(0, len(body)-200):])
	}
	if w := gated(h, "GET", "/page", "Sec-Fetch-Dest", "iframe"); w.Header().Get("Content-Security-Policy") != "frame-ancestors https://pc:*" {
		t.Errorf("CSP: %v", w.Header())
	}
	// スクリプトが読む部分的なHTMLには、何も足さない
	if w := gated(h, "GET", "/part", "Sec-Fetch-Dest", "empty"); w.Body.String() != "<p>部分</p>" {
		t.Errorf("部分: %s", w.Body)
	}
	if w := gated(h, "GET", "/sw.js", "Service-Worker", "script"); w.Code != 404 {
		t.Errorf("SWを通した: %d", w.Code)
	}
	if w := gated(h, "GET", sidePath+strconv.Itoa(port)+"/next?x=1", "Sec-Fetch-Dest", "iframe"); w.Header().Get("Location") != "https://pc:8601/next?x=1" {
		t.Errorf("別のサーバーの画面: %d %v", w.Code, w.Header())
	}
}

func TestGateAccess(t *testing.T) {
	a := &Access{hosts: []string{"pc:1"}, gates: []int{8601}, devices: []string{"phone"}, cache: map[string]cached{}, lookup: func(_ context.Context, ip string) (*Device, error) {
		return &Device{Name: map[string]string{"100.1": "phone"}[ip]}, nil
	}}
	h := a.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for _, c := range []struct {
		host, method string
		header       []string
		want         int
	}{
		{"pc:8601", "POST", nil, 200},
		{"pc:8601", "POST", []string{"Origin", "https://pc:8601"}, 200},
		{"pc:8601", "GET", []string{"Origin", "https://pc:8602", "Sec-Fetch-Site", "same-site"}, 200},
		{"pc:8601", "GET", []string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate"}, 200},
		{"pc:8601", "POST", []string{"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate"}, 403}, // よそのサイトのフォーム
		{"pc:8601", "GET", []string{"Origin", "https://evil.example", "Upgrade", "websocket"}, 403},
		{"pc:8601", "GET", []string{"Origin", "null"}, 403},
		{"pc:8601", "GET", []string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "no-cors"}, 403},
		{"pc:8601", "GET", []string{"X-Forwarded-For", "100.1"}, 200},
		{"pc:8601", "GET", []string{"X-Forwarded-For", "100.2"}, 403},
		{"pc:8601", "GET", []string{"Tailscale-Funnel-Request", "?1"}, 403},
		{"evil:8601", "GET", nil, 421},
		{"pc:8605", "GET", nil, 421},
		{"pc:1", "POST", nil, 405},
		{"pc:1", "GET", []string{"Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "cors"}, 403}, // 開発サーバーの画面から、PCのファイルは読めない
		{"pc:1", "GET", []string{"Sec-Fetch-Site", "same-origin", "Sec-Fetch-Mode", "cors"}, 200},
	} {
		r := httptest.NewRequest(c.method, "/api/home", nil)
		r.Host = c.host
		for i := 0; i < len(c.header); i += 2 {
			r.Header.Set(c.header[i], c.header[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s %s %v: %d、期待は %d", c.method, c.host, c.header, w.Code, c.want)
		}
	}
}

func TestLocalURL(t *testing.T) {
	for in, want := range map[string]string{
		"http://localhost:5173/a?b=1#c": "/localhost:5173/a?b=1#c", "localhost:3000": "/localhost:3000", "http://127.0.0.1:8000/": "/localhost:8000/", "http://[::1]:5173": "/localhost:5173",
		"https://pc.ts.net:8600/localhost:5173/a": "/localhost:5173/a", "https://example.com/": "", "/mado/web/app.js:300": "", "localhost": "", "localhost:99999": "",
	} {
		got := ""
		if port, rest, ok := splitLocal(in); ok {
			got = localLink(port, rest)
		}
		if got != want {
			t.Errorf("%s → %q、期待は %q", in, got, want)
		}
	}
}

// 検索はプロジェクトごとにまとまり、最近変わったものとファイルが上に来る
func TestSearchGroups(t *testing.T) {
	home := tempDir(t)
	old, now := time.Now().AddDate(-1, 0, 0), time.Now()
	for p, at := range map[string]time.Time{
		"p/new/main.go": old, "p/new/src/main/Main.kt": old, "p/new/readme.md": now, "p/old/main.go": old, "p/old/main/x.go": old,
		"p/main.txt": old, "docs/main/a.md": old, "wt/repo/t1/main.go": old,
	} {
		write(t, home+"/"+p, "x")
		os.Chtimes(home+"/"+p, at, at)
	}
	f := &Fence{home: home, roots: []string{home}, hidden: []string{home + "/wt"}}
	s := newIndex(f, []string{home}, nil, home+"/p").Since(time.Now())
	list := func(q, here string) (out []string) {
		for _, g := range s.Search(q, here) {
			out = append(out, strings.TrimPrefix(g.Path, home+"/")+":"+strings.TrimPrefix(g.Hits[0].Path, g.Path))
		}
		return out
	}
	got := list("main", "")
	if len(got) != 5 || got[0] != "p/new:/main.go" || !slices.Contains(got, "p:/main.txt") || !slices.Contains(got, "wt/repo:/t1/main.go") || !slices.Contains(got, "docs:/main") {
		t.Errorf("まとまり: %v", got)
	}
	if got := list("main", home+"/p/old/x.go"); got[0] != "p/old:/main.go" {
		t.Errorf("開いているプロジェクト: %v", got)
	}
	if got := list("old", ""); len(got) != 1 || got[0] != "p/old:" {
		t.Errorf("プロジェクトの名前: %v", got)
	}
	if n := s.Search("main", "")[0].Total; n != 3 {
		t.Errorf("件数 %d", n)
	}
}

// 折り返した続きは字下げにそろい、写したときの文字は元のまま
func TestHang(t *testing.T) {
	code, _ := codeHTML("a\n    b\n\t\tc\n"+strings.Repeat(" ", 40)+"d\nx\ty\n", "a.txt", 1)
	var got []string
	for _, l := range strings.Split(code, `<div class="l"`)[1:] {
		_, h, _ := strings.Cut(l[:strings.IndexByte(l, '>')], "--h:")
		got = append(got, strings.Trim(h, `"`))
	}
	if want := []string{"", "6", "12", "16", "4"}; !slices.Equal(got, want) {
		t.Errorf("ずらす幅 %q、期待は %q", got, want)
	}
	if got, _, _ := renderMarkdown([]byte("```\n    a\n```\n\n<span style=\"--h:6;color:red\">x</span>"), links{}); !strings.Contains(got, `<span class="ln" style="--h:6">    a`) || strings.Contains(got, "red") {
		t.Errorf("文書の中のコード: %s", got)
	}
	src := "if a {\n\n\tb()\n}"
	text := regexp.MustCompile("<[^>]*>").ReplaceAllString(snippetHTML(src, "go"), "")
	if text != src {
		t.Errorf("元の文字が変わった: %q", text)
	}
}

// 空のフォルダでも、一覧は [] で返す。項目ごと省くと、画面とAndroidの「ファイル」が故障と受け取る
func TestEmptyDir(t *testing.T) {
	home, _, h := setup(t)
	if err := os.MkdirAll(filepath.Join(home, "空"), 0o755); err != nil {
		t.Fatal(err)
	}
	if body := get(h, "/api/doc?p="+url.QueryEscape(filepath.Join(home, "空"))).Body.String(); !strings.Contains(body, `"ls":[]`) {
		t.Errorf("空のフォルダの一覧がない: %s", body)
	}
	write(t, filepath.Join(home, "a.md"), "# a")
	if body := get(h, "/api/doc?p="+url.QueryEscape(filepath.Join(home, "a.md"))).Body.String(); strings.Contains(body, `"ls"`) {
		t.Errorf("ファイルに一覧が付いている: %s", body)
	}
	shut := filepath.Join(home, "読めない")
	if err := os.MkdirAll(shut, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(shut, 0)
	defer os.Chmod(shut, 0o755)
	if got := get(h, "/api/doc?p="+url.QueryEscape(shut)).Code; got != http.StatusForbidden && os.Getuid() > 0 { // 管理者と、許可の仕組みが違うWindowsでは確かめない
		t.Errorf("読めないフォルダが空に見える: %d", got)
	}
}

// 種類で絞った一覧にも、道具が書いただけのファイルは出さない。変わったコードの名前は、新しい順で重ねない
func TestRecentSkipsNoise(t *testing.T) {
	home, srv, _ := setup(t)
	now := time.Now()
	for i, p := range []string{"p/a/README.md", "p/a/dist/report.md", "p/a/x/main.go", "p/a/y/main.go", "p/a/z/util.go"} {
		full := filepath.Join(home, p)
		write(t, full, "x")
		at := now.Add(-time.Duration(i) * time.Minute)
		if err := os.Chtimes(full, at, at); err != nil {
			t.Fatal(err)
		}
	}
	snap := srv.index.Since(now.Add(time.Second))
	for _, e := range snap.Recent(func(k Kind) bool { return k == KMd }, 50, 50) {
		if strings.Contains(e.Path, "/dist/") {
			t.Errorf("作り直されるだけのファイルが出ている: %s", e.Path)
		}
	}
	_, code := snap.Made(20, 14)
	if i := slices.IndexFunc(code, func(c Coded) bool { return c.Path == home+"/p/a" }); i < 0 || !slices.Equal(code[i].Names, []string{"main.go", "util.go"}) {
		t.Errorf("変わったコードの名前: %+v", code)
	}
}

// 1つのフォルダへまとめて書かれた写真は出し、あちこちへ一度に写されたものは出さない
func TestRecentBursts(t *testing.T) {
	home, srv, _ := setup(t)
	now := time.Now().Truncate(time.Second)
	for i := range 30 {
		for _, p := range []string{fmt.Sprintf("p/a/photos/%02d.png", i), fmt.Sprintf("p/b/d%d/%02d.png", i%5, i)} {
			write(t, filepath.Join(home, p), "x")
			if err := os.Chtimes(filepath.Join(home, p), now, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	got := map[string]int{}
	for _, e := range srv.index.Since(now.Add(time.Second)).Recent(func(k Kind) bool { return k == KImage }, 500, 500) {
		got[strings.Split(strings.TrimPrefix(e.Path, home+"/p/"), "/")[0]]++
	}
	if got["a"] != 30 || got["b"] != 0 {
		t.Errorf("一度に書かれた画像: %v", got)
	}
}

func TestStampKeepsApkReadable(t *testing.T) {
	apk, err := os.ReadFile("dist/mado.apk")
	if err != nil {
		t.Skip("make apk の後だけ確かめる")
	}
	const origin = "https://pc.example.ts.net:8600"
	once, err := stamp(apk, "https://old.example.ts.net:8600")
	if err != nil {
		t.Fatal(err)
	}
	out, err := stamp(once, origin)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte(origin)) || bytes.Contains(out, []byte("old.example")) {
		t.Fatal("接続先が入れ替わっていない")
	}
	z, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.ReadFile(z, "AndroidManifest.xml"); err != nil {
		t.Fatal(err)
	}
	if _, err := stamp([]byte("PK\x05\x06"), origin); err == nil {
		t.Fatal("壊れたAPKを受け取った")
	}
}

func TestStandardConfig(t *testing.T) {
	home := tempDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/.config")
	c := standard(home)
	if c.Projects != "" || len(c.Hidden) != len(tempHidden) || c.Places[len(c.Places)-1].Path != "~" {
		t.Fatalf("何もないホーム: %+v", c)
	}
	write(t, home+"/dev/app/a.md", "a")
	write(t, home+"/.claude/plans/a.md", "a")
	if c = standard(home); c.Projects != "~/dev" || !slices.Equal(c.Hidden, append(slices.Clone(tempHidden), "~/.claude/plans")) {
		t.Fatalf("フォルダを見つけていない: %+v", c)
	}
	if (Names{home, ""}).URL("/tmp/a.log", 0) != "/f/tmp/a.log" {
		t.Fatal("projects が空のとき、ホームの外を取り違えた")
	}
}
