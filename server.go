package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"html"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/gzhttp"
)

//go:embed all:web
var embedded embed.FS

type Server struct {
	fence  *Fence
	names  Names
	app    string // Androidアプリのファイル。作っていなければ存在しない
	host   string // スマホから見た、このPCの名前とポート
	index  *Index
	places []Place
	key    []byte
	data   string
	thumbs chan struct{}
	shots  Once
	stills Once
	parts  Parts

	desk    *Desk
	keep    *Keeper
	listen  string // PCの中から自分を開くときのアドレス。撮影に使う
	servers *Servers
	proxy   http.Handler
	small   func(http.Handler) http.HandlerFunc // 圧縮して送る

	build   string // 画面側ファイルの版。中身が変わればURLも変わる
	vendor  string // 外部の部品だけの版。画面を直しても変わらず、端末に残せる
	shell   []byte
	shellEn []byte
	web     fs.FS
}

const appCSP = "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' https: data: blob:; " +
	"media-src 'self'; font-src 'self' data:; connect-src 'self'; worker-src 'self' blob:; frame-src 'self'%s; manifest-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

func fail(w http.ResponseWriter, r *http.Request, err error) {
	ja := reqJa(r)
	switch {
	case errors.Is(err, errOutside), errors.Is(err, errSecret):
		http.Error(w, errText(ja, err), http.StatusForbidden)
	case errors.Is(err, fs.ErrNotExist):
		http.Error(w, tr(ja, "ファイルが見つかりません"), http.StatusNotFound)
	case errors.Is(err, fs.ErrPermission):
		http.Error(w, tr(ja, "PC側で読み取りが許可されていません"), http.StatusForbidden)
	default:
		log.Print(err)
		http.Error(w, tr(ja, "PCでこのファイルを読めませんでした。少し待って、もう一度開いてください"), http.StatusInternalServerError)
	}
}

func sendJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func rawHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:")
}

func (s *Server) prepareWeb(web fs.FS) error {
	h, vendor := fnv.New64a(), fnv.New64a()
	if err := fs.WalkDir(web, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(web, p)
		h.Write([]byte(p))
		h.Write(b)
		if strings.HasPrefix(p, "vendor/") {
			vendor.Write([]byte(p))
			vendor.Write(b)
		}
		return err
	}); err != nil {
		return err
	}
	fmt.Fprint(h, s.names.home, "\n", s.names.projects, s.servers.gates) // 端末に残した画面の枠も、設定に合わせて入れ替える
	s.web, s.build, s.vendor = web, fmt.Sprintf("%x", h.Sum64()), fmt.Sprintf("%x", vendor.Sum64())
	page, err := fs.ReadFile(web, "index.html")
	built := strings.NewReplacer("__BUILD__", s.build, "__VENDOR__", s.vendor, "__HOME__", html.EscapeString(s.names.home), "__PROJECTS__", html.EscapeString(s.names.projects), "__TAKEN__", strings.Join(taken, " ")).Replace(string(page))
	s.shell = []byte(built)
	s.shellEn = []byte(strings.Replace(built, `<html lang="ja">`, `<html lang="en">`, 1))
	return err
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.proxy = s.newProxy()
	page := func(w http.ResponseWriter, r *http.Request) {
		frames := ""
		for _, g := range s.servers.gates {
			frames += " " + s.gateOrigin(r, g)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Vary", "Accept-Language")
		w.Header().Set("Content-Security-Policy", fmt.Sprintf(appCSP, frames))
		if reqJa(r) {
			w.Write(s.shell)
		} else {
			w.Write(s.shellEn)
		}
	}
	// どのパスを指すかは画面側が読み取る。開いているサイトが枠の中で移ってきたときは、行き先を親の画面へ伝え、サイトのフォルダの中で開き直す
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-Fetch-Dest") != "iframe" {
			page(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "sandbox allow-scripts")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, `<script>parent.postMessage({mado:"open",to:location.pathname+location.search+location.hash},"*")</script>`)
	})
	mux.HandleFunc("/api/", http.NotFound)
	mux.HandleFunc("/favicon.ico", http.NotFound)

	static := func(name, cache string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			b, err := fs.ReadFile(s.web, name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			if ct := mimeTypes[extOf(name)]; ct != "" {
				w.Header().Set("Content-Type", ct)
			}
			w.Header().Set("Cache-Control", cache)
			w.Write([]byte(strings.NewReplacer("__BUILD__", s.build, "__VENDOR__", s.vendor, "__SERVED__", strings.Join(served, " ")).Replace(string(b))))
		}
	}
	mux.HandleFunc("/sw.js", static("sw.js", "no-cache"))
	mux.HandleFunc("/manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		b, err := fs.ReadFile(s.web, "manifest.webmanifest")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		out := strings.ReplaceAll(string(b), "__BUILD__", s.build)
		if !reqJa(r) {
			out = strings.NewReplacer(`"description": "PCのファイルを開く窓"`, `"description": "`+tr(false, "PCのファイルを開く窓")+`"`, `"lang": "ja"`, `"lang": "en"`).Replace(out)
		}
		w.Header().Set("Content-Type", "application/manifest+json")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Vary", "Accept-Language")
		io.WriteString(w, out)
	})
	// 更新の直後は、古い画面が前の版のURLで部品を取りに来る。今の版を返し、保存はさせない。
	assets := func(prefix, dir, now string) {
		mux.HandleFunc(prefix+"{version}/{file...}", func(w http.ResponseWriter, r *http.Request) {
			cache, name := "public, max-age=31536000, immutable", r.PathValue("file")
			if r.PathValue("version") != now {
				cache = "no-store"
			}
			if ct := mimeTypes[extOf(name)]; ct != "" {
				w.Header().Set("Content-Type", ct)
			}
			w.Header().Set("Cache-Control", cache)
			http.ServeFileFS(w, r, s.web, dir+name)
		})
	}
	assets("/a/", "", s.build)
	assets("/v/", "vendor/", s.vendor)

	mux.HandleFunc("/api/home", s.handleHome)
	mux.HandleFunc("/api/doc", s.handleDoc)
	mux.HandleFunc("/api/chunk", s.handleChunk)
	mux.HandleFunc("/api/search", s.handleSearch)
	mux.HandleFunc("/api/server", s.handleServer)
	mux.HandleFunc("POST /api/answer", s.handleAnswer)
	mux.HandleFunc("/api/run", s.handleRun)

	small, err := gzhttp.NewWrapper(gzhttp.EnableZstd(true), gzhttp.PreferZstd(true), gzhttp.MinSize(600))
	if err != nil {
		log.Fatal(err)
	}
	s.small = small
	root := http.NewServeMux()
	pages := small(mux)
	root.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// AIのアプリなどが、画面を開かずに画像や音声の中身を読みに来たときは、中身を返す
		if p, _ := s.names.Path(r.URL.EscapedPath()); p != "" && isMedia(p) && r.Header.Get("Sec-Fetch-Mode") != "navigate" {
			s.sendRaw(w, r, p)
			return
		}
		pages.ServeHTTP(w, r)
	})
	// 動画や画像は Range のまま流し、更新の通知はためずに送るので、圧縮を通さない。
	root.HandleFunc("/raw/", s.handleRaw)
	root.HandleFunc("/thumb", s.handleThumb)
	root.HandleFunc("/view/", s.handleView)
	root.HandleFunc("/api/watch", s.handleWatch)
	root.HandleFunc("/api/desk", s.handleDesk)
	root.HandleFunc("/api/news", s.handleNews)
	root.HandleFunc("/pc/", s.handlePC)
	root.HandleFunc("/mado.apk", s.handleApp)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if g, ok := gateOf(s.servers.gates, r.Host); ok {
			s.handleGate(w, r, g)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if from, ok := sitePart(r); ok {
			s.fromSite(w, r, from)
			return
		}
		root.ServeHTTP(w, r)
	})
}

func (s *Server) handleRaw(w http.ResponseWriter, r *http.Request) {
	s.sendRaw(w, r, unslash(strings.TrimPrefix(r.URL.Path, "/raw")))
}

func (s *Server) sendRaw(w http.ResponseWriter, r *http.Request, path string) {
	n, err := s.fence.Resolve(path)
	if err == nil && n.info.IsDir() {
		err = errOutside
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	rawHeaders(w)
	if r.URL.Query().Has("save") {
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(filepath.Base(n.path)))
	}
	serveFile(w, r, n, inert)
}

// appVersion は、配布しているAndroidアプリの版。make apk が隣に書く。
func (s *Server) appVersion() int {
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(s.app), "version"))
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

func (s *Server) handleApp(w http.ResponseWriter, r *http.Request) {
	apk, err := os.ReadFile(s.app)
	if err != nil {
		http.Error(w, tr(reqJa(r), "アプリがまだありません。PCで make apk を実行してください"), http.StatusNotFound)
		return
	}
	if apk, err = stamp(apk, "https://"+s.host); err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Disposition", `attachment; filename="mado.apk"`)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "mado.apk", time.Time{}, bytes.NewReader(apk))
}

// inert は、スクリプトとして読み込まれないように、実行できる形式をただの文字として扱う。
func inert(ct string) string {
	if strings.Contains(ct, "html") || strings.Contains(ct, "javascript") || strings.Contains(ct, "css") {
		return "text/plain; charset=utf-8"
	}
	return ct
}

func (s *Server) handleDoc(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	w.Header().Set("Vary", "Accept-Language")
	n, err := s.fence.Resolve(q.Get("p"))
	if err != nil {
		fail(w, r, err)
		return
	}
	d, err := s.buildDoc(n, q.Has("source"), reqJa(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	if d.Kind == KDir && !s.fence.isRoot(n.path) {
		for _, v := range s.servers.List(0) {
			if within(v.Dir, n.path) {
				d.Servers = append(d.Servers, v)
			}
		}
		d.Scripts = s.scripts(n)
	}
	sendJSON(w, d)
}

func (s *Server) handleChunk(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	n, err := s.fence.Resolve(q.Get("p"))
	if err == nil && n.info.IsDir() {
		err = errOutside
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	from, end := int64(-1), n.info.Size()
	if v := q.Get("from"); v != "" {
		from, err = strconv.ParseInt(v, 10, 64)
	} else if v := q.Get("before"); v != "" {
		end, err = strconv.ParseInt(v, 10, 64)
	}
	if err != nil || end < 0 || (q.Has("from") && from < 0) {
		http.Error(w, tr(reqJa(r), "読み出す位置が正しくありません"), http.StatusBadRequest)
		return
	}
	c, err := readChunk(n, from, end)
	if err != nil {
		fail(w, r, err)
		return
	}
	sendJSON(w, c)
}

var recentGroups = map[string][]Kind{
	"doc": {KMd, KPDF, KTable, KText}, "web": {KHTML}, "media": {KImage, KVideo, KAudio}, "code": {KCode},
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	ja := reqJa(r)
	w.Header().Set("Vary", "Accept-Language")
	q := r.URL.Query()
	snap := s.index.Current()
	if q.Has("fresh") || snap.started.IsZero() {
		snap = s.index.Since(time.Now().Add(-3 * time.Second))
	}
	kinds := recentGroups[q.Get("g")]
	want := func(k Kind) bool {
		for _, x := range kinds {
			if x == k {
				return true
			}
		}
		return len(kinds) == 0
	}
	places := []Hit{}
	for _, p := range s.places {
		if n, err := s.fence.Resolve(p.Path); err == nil {
			places = append(places, Hit{Path: n.path, Kind: KDir, Time: n.info.ModTime().UnixMilli()})
		}
	}
	names := map[string]string{}
	for _, p := range s.places {
		name := p.Name
		if p.Path == s.names.home && (name == "ホーム" || name == "Home") {
			name = tr(ja, "ホーム")
		}
		names[p.Path] = name
	}
	s.desk.mu.Lock()
	agents := s.desk.known()
	s.desk.mu.Unlock()
	out := map[string]any{"agents": agents, "places": places, "names": names, "app": s.appVersion(), "servers": s.servers.List(400 * time.Millisecond)}
	if len(kinds) > 0 {
		out["recent"] = snap.Recent(want, 80, 4)
	} else {
		made, code := snap.Made(12, 14)
		for i := range made {
			s.peek(&made[i])
		}
		out["made"], out["code"] = made, code
	}
	sendJSON(w, out)
}

var pastedLine = regexp.MustCompile(`(?::(\d+)(?::\d+)?|#L(\d+).*)$`)

// pastedPath は、チャットからコピーした「/home/…/a.go:42」「file:///…」「~/…」を実在するファイルに直す。
func (s *Server) pastedPath(q string) (*Node, int) {
	q = strings.Trim(strings.TrimSpace(q), "`\"'<>()「」 ")
	if u, err := url.Parse(q); err == nil && (u.Scheme == "file" || strings.HasPrefix(u.Scheme, "http")) {
		line := 0
		if q = unslash(u.Path); u.Scheme != "file" {
			q, line = s.names.Path(u.EscapedPath())
		}
		if line > 0 {
			q += ":" + strconv.Itoa(line)
		} else if u.Fragment != "" {
			q += "#" + u.Fragment
		}
	}
	q = filepath.ToSlash(q)
	if rest, ok := strings.CutPrefix(q, "~/"); ok {
		q = in(s.names.home, rest)
	} else if s.names.projects != "" && q != "" && !filepath.IsAbs(q) {
		q = in(s.names.projects, q) // 「mado/web/app.js:300」のような書き方
	}
	if n, err := s.fence.Resolve(q); err == nil {
		return n, 0
	}
	if m := pastedLine.FindStringSubmatch(q); m != nil {
		if n, err := s.fence.Resolve(strings.TrimSuffix(q, m[0])); err == nil {
			line, _ := strconv.Atoi(m[1] + m[2])
			return n, line
		}
	}
	if dec, err := url.PathUnescape(q); err == nil && dec != q {
		return s.pastedPath(dec)
	}
	return nil, 0
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if len(q) > 4096 {
		http.Error(w, tr(reqJa(r), "検索語が長すぎます"), http.StatusBadRequest)
		return
	}
	snap := s.index.Current()
	if snap.started.IsZero() {
		snap = s.index.Since(time.Now())
	} else {
		go s.index.Since(time.Now().Add(-20 * time.Second))
	}
	out := map[string]any{"groups": snap.Search(strings.ReplaceAll(q, "/", " "), r.URL.Query().Get("at"))}
	if port, rest, ok := splitLocal(strings.Trim(strings.TrimSpace(q), "`\"'<>()「」")); ok {
		out["server"] = localLink(port, rest)
	}
	if n, line := s.pastedPath(q); n != nil {
		k := KDir
		if !n.info.IsDir() {
			k = kindOf(n.path)
		}
		out["exact"] = Hit{Path: n.path, Kind: k, Time: n.info.ModTime().UnixMilli(), Size: n.info.Size()}
		out["line"] = line
	}
	sendJSON(w, out)
}

// handleWatch は、開いているファイルが変わったら版を送る。見ている間だけ確認する。
func (s *Server) handleWatch(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("p")
	if _, err := s.fence.Resolve(p); err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	rc := http.NewResponseController(w)
	last, idle := "", 0
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		v := "gone"
		if n, err := s.fence.Resolve(p); err == nil {
			v = s.version(n)
		}
		idle++
		msg := ""
		if v != last {
			msg = "data: " + v + "\n\n"
		} else if idle >= 20 {
			msg = ": ping\n\n"
		}
		if msg != "" {
			last, idle = v, 0
			if _, err := w.Write([]byte(msg)); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}
