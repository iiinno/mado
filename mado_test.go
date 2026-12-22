package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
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

// setup は、秘密のファイルや外へのリンクを含む小さなホームと、本番と同じ組み立てのサーバーを作る。
func setup(t *testing.T) (home string, srv *Server, h http.Handler) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside, _ := filepath.EvalSymlinks(t.TempDir())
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
	srv = &Server{fence: f, names: Names{home, home + "/p"}, index: newIndex(f, []string{home, home + "/.t3/scratch"}, []string{"node_modules"}), key: make([]byte, 32), data: home + "/data", thumbs: make(chan struct{}, 1)}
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

func TestPasted(t *testing.T) {
	home, srv, _ := setup(t)
	for q, line := range map[string]int{
		home + "/p/app.js:1": 1, "~/p/app.js": 0, "app.js:1": 1, "https://pc:1/app.js:1": 1, "https://pc:1/~/p/app.js": 0,
		"https://pc:1/f" + home + "/p/app.js#L1": 1, "file://" + home + "/p/app.js": 0,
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
		for _, u := range []string{"/raw" + home + p, "/api/doc?p=" + url.QueryEscape(home+p), "/api/chunk?p=" + url.QueryEscape(home+p), "/thumb?p=" + url.QueryEscape(home+p), "/api/watch?p=" + url.QueryEscape(home+p)} {
			if w := get(h, u); w.Code == 200 {
				t.Errorf("%s が %d を返した", u, w.Code)
			}
		}
	}
	for _, hit := range s.index.Since(time.Now()).Search("id_ed25519", 9) {
		t.Errorf("検索に秘密のファイルが出た: %s", hit.Path)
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
	for _, good := range []string{"/sub/b.go:12", "/raw" + home + "/p/i.png"} {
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
	for _, good := range []string{link + `:12"`, link + `"`, "<dt>tags</dt><dd>a</dd><dd>b</dd>", `<div class="tbl"><div class="sc"><table>`, `<div class="code" data-lang="go">`} {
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
	prefix := strings.TrimSuffix(page, home+"/p/page.html")
	for p, want := range map[string]int{"/p/app.js": 200, "/other/secret-plan.md": 403, "/p/ok/secret-plan.md": 403, "/p/app2.js": 403, "/p/.env": 403, "/top.html": 403} {
		if w := get(h, prefix+home+p); w.Code != want {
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
	prefix = strings.TrimSuffix(page, home+"/p/page.html")
	if w := get(h, "/view/AAAA"+prefix[10:]+home+"/p/app.js"); w.Code != 403 {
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
	if !strings.HasSuffix(d.Site, web+"/dist") {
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
	w := get(h, "/raw"+home+"/p/big.txt", "Range", "bytes=10-19")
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
