package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// 手元のHTMLはスクリプトごと動かすが、このアプリとは別の出どころ(opaque origin)として隔離する。
// 隔離したページが読めるのは、URLに入っている署名付きの範囲(HTMLのあるリポジトリかプロジェクト)だけ。

const sandboxCSP = "sandbox allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-pointer-lock"

var b64 = base64.RawURLEncoding

func loadKey(path string) ([]byte, error) {
	key, err := os.ReadFile(path)
	if err == nil && len(key) == 32 {
		return key, nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	key = make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return key, os.WriteFile(path, key, 0o600)
}

func (s *Server) sign(scope string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(scope))
	return b64.EncodeToString(m.Sum(nil)[:18])
}

// viewScope は、HTMLが部品として読める範囲を決める。
func (s *Server) viewScope(file string) string {
	dir := dirOf(file)
	for d := dir; !s.fence.isRoot(d) && !isTop(d); d = dirOf(d) {
		if _, err := os.Lstat(d + "/.git"); err == nil {
			return d
		}
	}
	if s.fence.isRoot(dir) {
		return file // ホーム直下のHTMLに、ホーム全体を読ませない
	}
	// gitで管理していないプロジェクトも、1つのフォルダとして扱う。隣のフォルダの画像を並べたHTMLが多い。
	for _, base := range append([]string{s.names.projects}, s.fence.hidden...) {
		if rest, ok := under(base, dir); ok && base != "" && rest != "" {
			first, _, _ := strings.Cut(rest, "/")
			return in(base, first)
		}
	}
	return s.topIndex(dir)
}

func (s *Server) token(file string) string {
	scope := s.viewScope(file)
	return "/view/" + s.sign(scope) + "." + b64.EncodeToString([]byte(scope))
}

func (s *Server) viewURL(n *Node) string { return s.token(n.path) + escape(slash(n.path)) }

// readToken は、署名を確かめてから、URLに入っている範囲を取り出す。
func (s *Server) readToken(path string) (token, scope, rest string, ok bool) {
	token, rest, _ = strings.Cut(strings.TrimPrefix(path, "/view/"), "/")
	sig, enc, _ := strings.Cut(token, ".")
	raw, err := b64.DecodeString(enc)
	scope = string(raw)
	return "/view/" + token, scope, unslash("/" + rest), err == nil && hmac.Equal([]byte(sig), []byte(s.sign(scope)))
}

func (s *Server) handleView(w http.ResponseWriter, r *http.Request) {
	token, scope, p, ok := s.readToken(r.URL.Path)
	if !ok {
		http.Error(w, tr(reqJa(r), "リンクが無効です"), http.StatusForbidden)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", sandboxCSP)
	h.Set("Access-Control-Allow-Origin", "*") // 隔離中のページは出どころが null になるため。範囲は署名で絞っている
	h.Set("Referrer-Policy", "same-origin")   // CSSとモジュールが自分の場所を伝え、fromSite がそれを使う。外のサイトには何も送らない

	if r.Method == "OPTIONS" {
		h.Set("Access-Control-Allow-Headers", "*")
		h.Set("Access-Control-Max-Age", "600")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	n, err := s.inScope(p, scope)
	if err != nil && errors.Is(err, fs.ErrNotExist) {
		n, err = s.nearPart(p, scope)
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	if n.info.IsDir() {
		if strings.HasSuffix(p, "/") {
			fail(w, r, fs.ErrNotExist)
			return
		}
		http.Redirect(w, r, token+escape(slash(n.path))+"/", http.StatusTemporaryRedirect)
		return
	}
	s.parts.used(scope, n)
	if kindOf(n.path) != KHTML {
		if r.Method == "POST" {
			http.Error(w, tr(reqJa(r), "読み取り専用です"), http.StatusMethodNotAllowed)
			return
		}
		serveFile(w, r, n, func(ct string) string { return ct })
		return
	}
	src, err := os.ReadFile(n.real)
	if err != nil {
		fail(w, r, err)
		return
	}
	site := s.openSite(n.path, scope, token, src)
	if r.Method == "POST" {
		s.handleKeep(w, r, site)
		return
	}
	src = site.rewrite(src)
	h.Set("Content-Type", "text/html; charset=utf-8")
	if cs := regexp.MustCompile(`(?i)<meta[^>]+charset=["']?([\w-]+)`).FindSubmatch(src[:min(len(src), 1024)]); cs != nil {
		h.Set("Content-Type", "text/html; charset="+string(cs[1]))
	}
	h.Set("Cache-Control", "no-cache")
	at := 0
	if i := bytes.Index(bytes.ToLower(src[:min(len(src), 4096)]), []byte("<head>")); i >= 0 {
		at = i + len("<head>")
	} else if i := bytes.IndexByte(src, '>'); i >= 0 && bytes.HasPrefix(bytes.ToLower(bytes.TrimSpace(src[:min(len(src), 64)])), []byte("<!doctype")) {
		at = i + 1
	}
	w.Write(src[:at])
	w.Write(site.shim(r.URL.Query().Get("mado") == "shot"))
	w.Write(src[at:])
}

var mimeTypes = map[string]string{
	"md": "text/plain; charset=utf-8", "txt": "text/plain; charset=utf-8", "log": "text/plain; charset=utf-8",
	"js": "text/javascript; charset=utf-8", "mjs": "text/javascript; charset=utf-8", "css": "text/css; charset=utf-8",
	"json": "application/json", "svg": "image/svg+xml", "webp": "image/webp", "avif": "image/avif", "ico": "image/x-icon",
	"mp4": "video/mp4", "m4v": "video/mp4", "mov": "video/mp4", "webm": "video/webm", "mkv": "video/webm", "ogv": "video/ogg",
	"mp3": "audio/mpeg", "m4a": "audio/mp4", "aac": "audio/aac", "wav": "audio/wav", "ogg": "audio/ogg", "oga": "audio/ogg", "opus": "audio/ogg", "flac": "audio/flac",
	"pdf": "application/pdf", "wasm": "application/wasm", "woff2": "font/woff2", "woff": "font/woff", "ttf": "font/ttf", "otf": "font/otf",
}

// serveFile は Range に対応したまま流す。ファイル全体をメモリーに載せない。
func serveFile(w http.ResponseWriter, r *http.Request, n *Node, mapType func(string) string) {
	f, err := os.Open(n.real)
	if err != nil {
		fail(w, r, err)
		return
	}
	defer f.Close()
	h := w.Header()
	ct := mimeTypes[extOf(n.path)]
	if ct == "" {
		ct = mime.TypeByExtension(filepath.Ext(n.path))
	}
	if ct == "" {
		ct = "application/octet-stream"
	}
	h.Set("Content-Type", mapType(ct))
	h.Set("ETag", `"`+fileVersion(n.info)+`"`)
	h.Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, "", n.info.ModTime(), f)
}
