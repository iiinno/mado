package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 開発サーバーへの窓口。https://<PC>:8601 への通信を、そのまま http://localhost:5173 へ流す。
// 開発サーバーからはPCのブラウザで開いたように、ページからは localhost で動いているように見せる。
//
//	通信の中の自分の名前     窓口のURLと localhost を、行きと帰りで読み替える
//	別のポートへの通信       web/shim.js が /__mado/8000/… に変え、同じ窓口を通す
//	クッキー                 ポートでは分かれないので、名前の頭にポートを付けて混ざらないようにする

const sidePath = "/__mado/"

type gateKey struct{}

// visit は、窓口を通る1回分の行き先。
type visit struct {
	port int    // 開発サーバーのポート
	gate string // 窓口のURL。https://pc.example.ts.net:8601
	page bool   // 画面として開いている
	to   Port
}

func hostname(hostport string) string {
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		return hostport
	}
	return h
}

func scheme(r *http.Request) string {
	if r.Header.Get("X-Forwarded-Proto") == "https" {
		return "https"
	}
	return "http"
}

func (s *Server) gateOrigin(r *http.Request, gate int) string {
	return scheme(r) + "://" + hostname(r.Host) + ":" + strconv.Itoa(gate)
}

// gateOf は、窓口に届いた要求なら、そのポートを返す。
func gateOf(gates []int, host string) (int, bool) {
	_, p, _ := net.SplitHostPort(host)
	n, _ := strconv.Atoi(p)
	for _, g := range gates {
		if g == n {
			return g, true
		}
	}
	return 0, false
}

func isPage(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "document", "iframe", "frame":
		return true
	}
	return false
}

func (s *Server) handleGate(w http.ResponseWriter, r *http.Request, gate int) {
	v := &visit{port: s.servers.behind(gate), gate: s.gateOrigin(r, gate), page: isPage(r)}
	if rest, ok := strings.CutPrefix(r.URL.Path, sidePath); ok {
		p, _, _ := strings.Cut(rest, "/")
		v.port, _ = strconv.Atoi(p)
		prefix := sidePath + p
		r.URL.Path, r.URL.RawPath = "/"+strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, prefix), "/"), strings.TrimPrefix(r.URL.RawPath, prefix)
		if v.page { // 別のサーバーの画面へ移るときは、そのサーバーの窓口で開く
			if g, err := s.servers.gate(v.port); err == nil {
				http.Redirect(w, r, s.gateOrigin(r, g)+r.URL.RequestURI(), http.StatusTemporaryRedirect)
				return
			}
		}
	}
	// 窓口は使い回すので、開発サーバーが裏に残る仕組みを登録すると、次に開く別のサーバーの画面を壊す
	if r.Header.Get("Service-Worker") != "" {
		http.NotFound(w, r)
		return
	}
	var err error
	if v.to, err = s.servers.find(v.port); err != nil {
		s.stopped(w, r, v, err)
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), gateKey{}, v))
	h := http.Handler(s.proxy)
	if r.Header.Get("Upgrade") == "" && r.Header.Get("Range") == "" && !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		h = s.small(h)
	}
	h.ServeHTTP(w, r)
}

func visitOf(r *http.Request) *visit { return r.Context().Value(gateKey{}).(*visit) }

func (s *Server) newProxy() *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		FlushInterval: -1, // ためずに流す
		Transport:     &http.Transport{DisableCompression: true, MaxIdleConnsPerHost: 32, IdleConnTimeout: 30 * time.Second, DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext},
		Rewrite: func(p *httputil.ProxyRequest) {
			v, out := visitOf(p.In), p.Out
			out.URL.Scheme, out.URL.Host, out.Host = "http", v.to.Addr, "localhost:"+strconv.Itoa(v.port)
			for k := range out.Header {
				if strings.HasPrefix(k, "Tailscale-") { // 名前やメールアドレスが入っている
					delete(out.Header, k)
				}
			}
			for _, k := range []string{"Origin", "Referer"} {
				if u := out.Header.Get(k); u != "" {
					out.Header.Set(k, s.toLocal(u))
				}
			}
			out.Header.Del("Accept-Encoding") // 中身を読み替えるので、圧縮はスマホへ送るときにかける
			if v.page {
				out.Header.Del("If-None-Match")
				out.Header.Del("If-Modified-Since")
			}
			sent := out.Header.Get("Cookie")
			out.Header.Del("Cookie")
			if own := ownCookies(sent, v.port); own != "" {
				out.Header.Set("Cookie", own)
			}
		},
		ModifyResponse: s.fromLocal,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() == nil {
				s.stopped(w, r, visitOf(r), err)
			}
		},
	}
}

// toLocal は、窓口のURLを localhost のURLに直す。
func (s *Server) toLocal(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	g, ok := gateOf(s.servers.gates, u.Host)
	if !ok {
		return raw
	}
	port, path := s.servers.behind(g), u.EscapedPath()
	if rest, ok := strings.CutPrefix(path, sidePath); ok {
		p, after, _ := strings.Cut(rest, "/")
		if n, err := strconv.Atoi(p); err == nil {
			port, path = n, "/"+after
		}
	}
	out := "http://localhost:" + strconv.Itoa(port) + path
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	return out
}

var (
	localOrigin = regexp.MustCompile(`^https?://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1\]):(\d+)`)
	localRef    = regexp.MustCompile(`(?i)(\b(?:src|href|action|poster)=["']?|\b(?:from|import)\s*\(?\s*["'])https?://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1\]):(\d+)`)
)

// toGate は、localhost のURLを窓口のURLに直す。動いていないポートは、そのまま返す。
func (s *Server) toGate(raw, own string) string {
	m := localOrigin.FindStringSubmatch(raw)
	if m == nil {
		return raw
	}
	port, _ := strconv.Atoi(m[1])
	g, err := s.servers.gate(port)
	if err != nil {
		return raw
	}
	return own[:strings.LastIndex(own, ":")+1] + strconv.Itoa(g) + raw[len(m[0]):]
}

func (s *Server) fromLocal(res *http.Response) error {
	v, h := visitOf(res.Request), res.Header
	for _, k := range []string{"Location", "Access-Control-Allow-Origin"} {
		if u := h.Get(k); u != "" {
			h.Set(k, s.toGate(u, v.gate))
		}
	}
	// 枠の中で開けるように外す。Clear-Site-Data と HSTS は、同じPCの別のポートのアプリにも効いてしまう
	for _, k := range []string{"X-Frame-Options", "Content-Security-Policy", "Content-Security-Policy-Report-Only", "Strict-Transport-Security", "Clear-Site-Data", "Cross-Origin-Resource-Policy", "Cross-Origin-Embedder-Policy", "Cross-Origin-Opener-Policy", "Alt-Svc"} {
		h.Del(k)
	}
	if set := h.Values("Set-Cookie"); len(set) > 0 {
		h.Del("Set-Cookie")
		for _, c := range set {
			h.Add("Set-Cookie", keepCookie(c, v.port, strings.HasPrefix(v.gate, "https:")))
		}
	}
	if strings.Contains(h.Get("Cache-Control"), "max-age") {
		h.Set("Cache-Control", "no-cache") // 窓口を別のサーバーが使うようになっても、前の中身を出さない
	}
	if !v.page || !strings.HasPrefix(h.Get("Content-Type"), "text/html") || res.StatusCode == http.StatusSwitchingProtocols {
		return nil
	}
	h.Set("Content-Security-Policy", "frame-ancestors "+v.gate[:strings.LastIndex(v.gate, ":")]+":*") // 枠に入れられるのは、このPCの画面だけ
	h.Set("Cache-Control", "no-store")
	h.Del("Content-Length")
	h.Del("Etag")
	res.ContentLength = -1
	js, err := fs.ReadFile(s.web, "shim.js")
	if err != nil {
		return err
	}
	tag := fmt.Appendf(nil, `<script data-port="%d" data-gates="%s">%s</script>`, v.port, strings.Trim(fmt.Sprint(s.servers.gates), "[]"), bytes.TrimSpace(js))
	if h.Get("Content-Type") == "text/html" { // 足したスクリプトの分だけ、文書の中の文字コードの指定が後ろへずれて読まれなくなる
		h.Set("Content-Type", "text/html; charset=utf-8")
	}
	res.Body = &pageBody{src: res.Body, tag: tag, fix: func(b []byte) []byte {
		return localRef.ReplaceAllFunc(b, func(m []byte) []byte {
			g := localRef.FindSubmatch(m)
			return append(append([]byte{}, g[1]...), s.toGate(string(m[len(g[1]):]), v.gate)...)
		})
	}}
	return nil
}

// pageBody は、届いた分から順に送りながら、最初に動かすスクリプトを足し、localhost を指すURLを読み替える。
type pageBody struct {
	src   io.ReadCloser
	tag   []byte
	fix   func([]byte) []byte
	begun bool
	held  []byte // タグの途中で切れた分。続きが届いてから送る
	ready []byte
	err   error
}

var headTag = regexp.MustCompile(`(?i)<head(?:\s[^>]*)?>`)

func (p *pageBody) Close() error { return p.src.Close() }
func (p *pageBody) Read(out []byte) (int, error) {
	for len(p.ready) == 0 {
		if p.err != nil {
			return 0, p.err
		}
		buf := make([]byte, 32<<10)
		n, err := p.src.Read(buf)
		p.err = err
		b := append(p.held, buf[:n]...)
		p.held = nil
		if err == nil {
			if i := bytes.LastIndexByte(b, '<'); i >= 0 && len(b)-i < 4<<10 && bytes.IndexByte(b[i:], '>') < 0 {
				b, p.held = b[:i:i], bytes.Clone(b[i:])
			}
		}
		if len(b) == 0 {
			continue
		}
		b = p.fix(b)
		if !p.begun {
			p.begun = true
			at := 0
			if m := headTag.FindIndex(b); m != nil {
				at = m[1]
			} else if bytes.HasPrefix(bytes.ToLower(bytes.TrimSpace(b[:min(len(b), 64)])), []byte("<!doctype")) {
				at = bytes.IndexByte(b, '>') + 1
			}
			b = bytes.Join([][]byte{b[:at], p.tag, b[at:]}, nil)
		}
		p.ready = b
	}
	n := copy(out, p.ready)
	p.ready = p.ready[n:]
	return n, nil
}

func cookieMark(port int) string { return "m" + strconv.Itoa(port) + "." }

// ownCookies は、その開発サーバーのクッキーだけを、元の名前に戻して返す。T3 Code など、同じPCの別のアプリのものは渡さない。
func ownCookies(sent string, port int) string {
	var out []string
	for c := range strings.SplitSeq(sent, ";") {
		if own, ok := strings.CutPrefix(strings.TrimSpace(c), cookieMark(port)); ok {
			out = append(out, own)
		}
	}
	return strings.Join(out, "; ")
}

func keepCookie(c string, port int, https bool) string {
	parts := strings.Split(c, ";")
	out := []string{cookieMark(port) + strings.TrimSpace(parts[0])}
	for _, a := range parts[1:] {
		a = strings.TrimSpace(a)
		switch k, _, _ := strings.Cut(strings.ToLower(a), "="); k {
		case "domain", "path", "secure", "partitioned", "":
		default:
			out = append(out, a)
		}
	}
	out = append(out, "Path=/")
	if https {
		out = append(out, "Secure")
	}
	return strings.Join(out, "; ")
}

// stopped は、開発サーバーにつながらないときの画面。起動し直されたら、自分で開き直す。
func (s *Server) stopped(w http.ResponseWriter, r *http.Request, v *visit, err error) {
	ja := reqJa(r)
	code, head, text := http.StatusBadGateway, tr(ja, "サーバーにつながりません"), errText(ja, err)
	if errors.Is(err, errNoServer) {
		head, text = tr(ja, "サーバーが止まっています"), trf(ja, "PCで localhost:%d をもう一度動かすと、自動で開きます。", v.port)
	}
	s.servers.refresh()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Accept-Language")
	if !v.page {
		http.Error(w, text, code)
		return
	}
	lang := "en"
	if ja {
		lang = "ja"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	fmt.Fprintf(w, `<!doctype html><html lang="%s"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><meta name="color-scheme" content="light dark"><title>%s</title>
<style>body{font:16px/1.7 system-ui,sans-serif;margin:0;padding:30vh 32px;text-align:center;background:light-dark(#eef1f2,#181c1d);color:light-dark(#181c1d,#dfe3e4)}h1{font-size:24px;margin:0 0 8px}</style>
<h1>%s</h1><p>%s</p>
<script>setInterval(async()=>{try{const r=await fetch(location.href,{method:"HEAD"});if(r.status!==502)location.reload()}catch{}},2000)</script>`, lang, html.EscapeString(head), html.EscapeString(head), html.EscapeString(text))
}

// handleServer は、localhost:5173 を開くためのURLを返す。
func (s *Server) handleServer(w http.ResponseWriter, r *http.Request) {
	port, _ := strconv.Atoi(r.URL.Query().Get("port"))
	s.servers.refresh()
	g, err := s.servers.gate(port)
	if err != nil {
		code := http.StatusConflict
		if errors.Is(err, errNoServer) {
			code = http.StatusNotFound
		}
		http.Error(w, errText(reqJa(r), err), code)
		return
	}
	p, _ := s.servers.find(port)
	s.servers.remember(port, p.Dir)
	sendJSON(w, map[string]any{"k": "server", "port": port, "dir": p.Dir, "at": s.gateOrigin(r, g), "own": ownScript(p)})
}
