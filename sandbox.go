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
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// 手元のHTMLはスクリプトごと動かすが、このアプリとは別の出どころ(opaque origin)として隔離する。
// 隔離したページが読めるのは、URLに入っている署名付きの範囲(HTMLのあるリポジトリかフォルダ)だけ。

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
	dir := filepath.Dir(file)
	for d := dir; !s.fence.isRoot(d) && d != "/"; d = filepath.Dir(d) {
		if _, err := os.Lstat(d + "/.git"); err == nil {
			return d
		}
	}
	if s.fence.isRoot(dir) {
		return file // ホーム直下のHTMLに、ホーム全体を読ませない
	}
	return dir
}

func (s *Server) viewURL(n *Node) string {
	scope := s.viewScope(n.path)
	return "/view/" + s.sign(scope) + "." + b64.EncodeToString([]byte(scope)) + (&url.URL{Path: n.path}).EscapedPath()
}

var rootRef = regexp.MustCompile(`(\s(?:src|href)=["'])/([^/"'][^"'?#]*)`)

// 隔離中は localStorage に触れただけで例外になる。ページが止まらないように、その場限りの代用品を置く。
const storageShim = `<script>(()=>{const mk=()=>{const m=new Map;return{getItem:k=>m.has(k+"")?m.get(k+""):null,setItem:(k,v)=>void m.set(k+"",v+""),removeItem:k=>void m.delete(k+""),clear:()=>m.clear(),key:i=>[...m.keys()][i]??null,get length(){return m.size}}};for(const n of["localStorage","sessionStorage"])Object.defineProperty(window,n,{value:mk(),configurable:true})})()</script>`

func (s *Server) handleView(w http.ResponseWriter, r *http.Request) {
	token, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/view/"), "/")
	sig, enc, _ := strings.Cut(token, ".")
	raw, err := b64.DecodeString(enc)
	scope := string(raw)
	if err != nil || !hmac.Equal([]byte(sig), []byte(s.sign(scope))) {
		http.Error(w, "リンクが無効です", http.StatusForbidden)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", sandboxCSP)
	h.Set("Access-Control-Allow-Origin", "*") // 隔離中のページは出どころが null になるため。範囲は署名で絞っている
	h.Set("Referrer-Policy", "no-referrer")

	p := "/" + rest
	if strings.HasSuffix(p, "/") {
		p += "index.html"
	}
	n, err := s.fence.Resolve(p)
	if err == nil && (!within(n.path, scope) || n.info.IsDir()) {
		err = errOutside
	}
	// リンクをたどった先も範囲の中にあることを確かめる。
	if err == nil {
		realScope, e := filepath.EvalSymlinks(scope)
		if e != nil || !within(n.real, realScope) {
			err = errOutside
		}
	}
	if err != nil {
		fail(w, err)
		return
	}
	if kindOf(n.path) != KHTML {
		serveFile(w, r, n, func(ct string) string { return ct })
		return
	}
	src, err := os.ReadFile(n.real)
	if err != nil {
		fail(w, err)
		return
	}
	// 「/assets/app.js」のような、公開先の一番上から始まる指定を、HTMLの隣にあるファイルへ向ける。
	dir := filepath.Dir(n.real)
	src = rootRef.ReplaceAllFunc(src, func(m []byte) []byte {
		g := rootRef.FindSubmatch(m)
		if ref, err := url.PathUnescape(string(g[2])); err == nil {
			if _, err := os.Stat(filepath.Join(dir, ref)); err == nil {
				return append(append([]byte{}, g[1]...), g[2]...)
			}
		}
		return m
	})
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
	w.Write([]byte(storageShim))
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
		fail(w, err)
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
