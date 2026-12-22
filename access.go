package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Device は Tailscale 本体に問い合わせて得た接続元。HTTPヘッダーの自己申告は使わない。
type Device struct {
	Name string
	OS   string
	User int64
	Tags []string
}

type Access struct {
	hosts   []string // Host ヘッダーとして受け付ける値
	gates   []int    // 開発サーバーへの窓口。mado と同じ名前で、ポートだけが違う
	devices []string // 空なら「自分のスマホとこのPC」だけ
	lookup  func(ctx context.Context, ip string) (*Device, error)

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	ok   bool
	name string
	at   time.Time
}

var tailscaled = &http.Client{
	Timeout: 5 * time.Second,
	Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", "/run/tailscale/tailscaled.sock")
	}},
}

func localAPI(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://local-tailscaled.sock/localapi/v0/"+path, nil)
	if err != nil {
		return err
	}
	res, err := tailscaled.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("tailscaled: %s", res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

type tsStatus struct {
	Self struct {
		HostName string
		DNSName  string
		UserID   int64
	}
	Peer map[string]struct {
		HostName     string
		DNSName      string
		OS           string
		UserID       int64
		TailscaleIPs []string
		Tags         []string
	}
}

func whois(ctx context.Context, ip string) (*Device, error) {
	var w struct {
		Node struct {
			Name         string
			ComputedName string
			User         int64
			Tags         []string
			Hostinfo     struct{ OS string }
		}
	}
	if err := localAPI(ctx, "whois?addr="+url.QueryEscape(ip), &w); err != nil {
		return nil, err
	}
	name, _, _ := strings.Cut(w.Node.Name, ".")
	return &Device{Name: name, OS: w.Node.Hostinfo.OS, User: w.Node.User, Tags: w.Node.Tags}, nil
}

func (a *Access) permits(d *Device, self *tsStatus) bool {
	if len(a.devices) > 0 {
		return slices.Contains(a.devices, d.Name)
	}
	if len(d.Tags) > 0 || d.User != self.Self.UserID {
		return false
	}
	selfName, _, _ := strings.Cut(self.Self.DNSName, ".")
	return d.Name == selfName || strings.EqualFold(d.OS, "android") || strings.EqualFold(d.OS, "ios")
}

func (a *Access) check(ctx context.Context, ip string) (string, bool) {
	a.mu.Lock()
	c, hit := a.cache[ip]
	a.mu.Unlock()
	if hit && time.Since(c.at) < 5*time.Minute {
		return c.name, c.ok
	}
	d, err := a.lookup(ctx, ip)
	if err != nil {
		return ip, false
	}
	var self tsStatus
	if len(a.devices) == 0 {
		if err := localAPI(ctx, "status?peers=false", &self); err != nil {
			return d.Name, false
		}
	}
	c = cached{ok: a.permits(d, &self), name: d.Name, at: time.Now()}
	a.mu.Lock()
	a.cache[ip] = c
	a.mu.Unlock()
	return c.name, c.ok
}

// sameName は、mado と同じ名前の Host か Origin かを見る。ポートは問わない。
func (a *Access) sameName(host string) bool {
	return slices.ContainsFunc(a.hosts, func(h string) bool { return hostname(h) == hostname(host) })
}

// writes は、GET のほかに受ける要求。答えと命令は mado の画面とアプリだけが付けられる印を、ページの保存は署名付きのURLを条件にする。
// 印のヘッダーは、ほかのサイトのページからは付けられない。付けようとするとブラウザが先に OPTIONS で問い合わせ、ここで断られる。
func writes(r *http.Request) bool {
	switch p := r.URL.Path; {
	case strings.HasPrefix(p, "/view/"):
		return r.Method == "OPTIONS" || r.Method == "POST"
	case strings.HasPrefix(p, "/pc/"):
		return r.Method == "POST" // handlePC が合言葉を確かめる
	case p == "/api/answer" || p == "/api/run":
		return r.Method == "POST" && r.Header.Get("X-Mado") == "1"
	}
	return false
}

func (a *Access) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ja := reqJa(r)
		_, gate := gateOf(a.gates, r.Host)
		// OPTIONS は、隔離したHTMLが独自のヘッダーを付けて読む前に、ブラウザが送る問い合わせ
		if !gate && r.Method != "GET" && r.Method != "HEAD" && !writes(r) {
			http.Error(w, tr(ja, "読み取り専用です"), http.StatusMethodNotAllowed)
			return
		}
		// DNSリバインディング対策。知らない Host は受けない。
		if !slices.Contains(a.hosts, r.Host) && !(gate && a.sameName(r.Host)) {
			http.Error(w, tr(ja, "不明なホスト名です"), http.StatusMisdirectedRequest)
			return
		}
		if r.Header.Get("Tailscale-Funnel-Request") != "" {
			http.Error(w, tr(ja, "インターネットからは開けません"), http.StatusForbidden)
			return
		}
		// 他サイトのページからの読み込みを断る。リンクで開く操作と、隔離したHTMLの部品だけは通す。
		// same-site は、同じPCの別のポートのページのこと。開発サーバーの画面に、PCのファイルは読ませない。
		_, part := sitePart(r)
		site, foreign := r.Header.Get("Sec-Fetch-Site"), false
		if gate { // 窓口は書き込みも通すので、WebSocketやフォームを含めて、送り主がこのPCの画面であることを確かめる
			from, err := url.Parse(r.Header.Get("Origin"))
			foreign = site == "cross-site" && r.Header.Get("Sec-Fetch-Mode") != "navigate" || r.Header.Get("Origin") != "" && (err != nil || !a.sameName(from.Host))
		} else {
			foreign = (site == "cross-site" || site == "same-site") && r.Header.Get("Sec-Fetch-Mode") != "navigate" && !strings.HasPrefix(r.URL.Path, "/view/") && !part
		}
		if foreign {
			http.Error(w, tr(ja, "他のサイトからは読み込めません"), http.StatusForbidden)
			return
		}
		// tailscale serve は X-Forwarded-For を接続元のIPで上書きする。ない場合はPC内からの直接接続。
		if ip := r.Header.Get("X-Forwarded-For"); ip != "" {
			if name, ok := a.check(r.Context(), ip); !ok {
				http.Error(w, trf(ja, "この端末(%s)は許可されていません。PCの config.json の devices に追加してください。", name), http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
