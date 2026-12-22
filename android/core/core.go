// Package core は、スマホのTailscaleがオフでもPCに届くよう、アプリの中だけでTailscaleにつなぐ。
//
// 画面(WebView)からは、この端末の中だけで待ち受けるプロキシーとして見える。通すのは、madoの動くPC宛てだけで、
// 暗号化はWebViewとPCの間で行うため、ここを流れる中身は読めない。
package core

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"

	"tailscale.com/envknob"
	"tailscale.com/ipn"
	"tailscale.com/net/netmon"
	"tailscale.com/tsnet"
)

// Host はアプリ側に頼む仕事。
type Host interface {
	// Interfaces は通信の口の一覧をJSONで返す。AndroidはGoの標準の方法での列挙を許さない。
	Interfaces() string
	// Changed は状態が変わるたびに呼ばれる。state は starting・login・ready・failed のどれか。
	// detail は login ならログインページのURL、failed なら理由。
	Changed(state, detail string)
}

const (
	proxyUser = "mado"
	dialWait  = 25 * time.Second
)

// Node は、tailnetの1台として動く通信部分。
type Node struct {
	srv    *tsnet.Server
	ln     net.Listener
	target string // PCの名前。ポートは問わない。開発サーバーは、madoと別のポートで開く
	token  string
	host   Host
	ctx    context.Context
	stop   context.CancelFunc
	ready  chan struct{}
	once   sync.Once
}

// SignedIn は、前にログインした記録があるかを返す。
func SignedIn(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "signed-in"))
	return err == nil
}

// Forget は、この端末のログインの記録を消す。Close の後に呼ぶ。
func Forget(dir string) error { return os.RemoveAll(dir) }

// Start は待ち受けをすぐに始め、Tailscaleへの接続は裏で進める。
// target は「ホスト名:ポート」。control は通常は空で、試験のときだけ指定する。
func Start(dir, name, target, control string, host Host) (*Node, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// 通信の記録をTailscaleへ送らない
	envknob.SetNoLogsNoSupport()
	os.Setenv("HOME", dir)
	netmon.RegisterInterfaceGetter(func() ([]netmon.Interface, error) { return parseInterfaces(host.Interfaces()) })

	secret := make([]byte, 24)
	rand.Read(secret)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	pc, _, err := net.SplitHostPort(target)
	if err != nil {
		return nil, err
	}
	n := &Node{ln: ln, target: pc, token: base64.RawURLEncoding.EncodeToString(secret), host: host, ready: make(chan struct{})}
	n.ctx, n.stop = context.WithCancel(context.Background())
	n.srv = &tsnet.Server{Dir: dir, Hostname: name, ControlURL: control, Logf: func(string, ...any) {}, UserLogf: func(string, ...any) {}}
	go n.serve()
	go n.connect(dir)
	return n, nil
}

func (n *Node) Port() int     { return n.ln.Addr().(*net.TCPAddr).Port }
func (n *Node) User() string  { return proxyUser }
func (n *Node) Token() string { return n.token }

// NetworkChanged は、回線が切り替わったことを伝える。name は今の回線の口の名前。
func (n *Node) NetworkChanged(name string) {
	setDefaultInterface(name)
	select {
	case <-n.ready:
		if m, ok := n.srv.Sys().NetMon.GetOK(); ok {
			m.InjectEvent()
		}
	default:
	}
}

func (n *Node) Close() {
	n.stop()
	n.ln.Close()
	n.srv.Close()
}

// SignOut は、tailnetからこの端末を外して止める。
func (n *Node) SignOut() error {
	n.stop() // 先に見張りを止める。続けると、ログアウト直後に次のログインを始めてしまう
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	lc, err := n.srv.LocalClient()
	if err == nil {
		err = lc.Logout(ctx)
	}
	n.Close()
	return err
}

func (n *Node) connect(dir string) {
	n.host.Changed("starting", "")
	err := n.follow(dir)
	if err != nil && n.ctx.Err() == nil {
		n.host.Changed("failed", err.Error())
	}
}

func (n *Node) follow(dir string) error {
	lc, err := n.srv.LocalClient() // ここで起動する
	if err != nil {
		return err
	}
	w, err := lc.WatchIPNBus(n.ctx, ipn.NotifyInitialState)
	if err != nil {
		return err
	}
	defer w.Close()
	for {
		m, err := w.Next()
		if err != nil {
			return err
		}
		if m.ErrMessage != nil {
			n.host.Changed("failed", *m.ErrMessage)
		}
		if m.BrowseToURL != nil && *m.BrowseToURL != "" {
			n.host.Changed("login", *m.BrowseToURL)
		}
		if m.State == nil {
			continue
		}
		switch *m.State {
		case ipn.Running:
			os.WriteFile(filepath.Join(dir, "signed-in"), nil, 0o600)
			n.once.Do(func() { close(n.ready) })
			n.host.Changed("ready", "")
		case ipn.NeedsLogin:
			if err := lc.StartLoginInteractive(n.ctx); err != nil {
				return err
			}
		case ipn.NeedsMachineAuth:
			n.host.Changed("failed", "Tailscaleの管理画面で、この端末の承認が必要です。")
		}
	}
}

// ---- プロキシー ----

func (n *Node) serve() {
	for {
		c, err := n.ln.Accept()
		if err != nil {
			return
		}
		go n.handle(c)
	}
}

func (n *Node) allowed(r *http.Request) bool {
	r.Header.Set("Authorization", r.Header.Get("Proxy-Authorization"))
	u, p, ok := r.BasicAuth()
	return ok && u == proxyUser && subtle.ConstantTimeCompare([]byte(p), []byte(n.token)) == 1
}

func (n *Node) handle(c net.Conn) {
	defer c.Close()
	br, to := bufio.NewReader(c), ""
	for {
		c.SetReadDeadline(time.Now().Add(time.Minute))
		r, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		// ほかのアプリもこの待ち受けには触れられる。合言葉を知るこのアプリだけを通す。
		if !n.allowed(r) {
			io.WriteString(c, "HTTP/1.1 407 Proxy Authentication Required\r\nProxy-Authenticate: Basic realm=\"mado\"\r\nContent-Length: 0\r\n\r\n")
			continue
		}
		if pc, _, err := net.SplitHostPort(r.Host); err != nil || r.Method != http.MethodConnect || pc != n.target {
			io.WriteString(c, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			return
		}
		to = r.Host
		break
	}
	c.SetReadDeadline(time.Time{})
	up, err := n.dial(to)
	if err != nil {
		log.Printf("mado: PCへ届きません: %v", err)
		io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	defer up.Close()
	io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
	done := make(chan struct{}, 2)
	pipe := func(dst net.Conn, src io.Reader) {
		io.Copy(dst, src)
		if h, ok := dst.(interface{ CloseWrite() error }); ok {
			h.CloseWrite()
		}
		done <- struct{}{}
	}
	go pipe(up, br)
	go pipe(c, up)
	<-done
	select { // 片方が閉じたら、残りは少しだけ待つ
	case <-done:
	case <-time.After(5 * time.Second):
	case <-n.ctx.Done():
	}
}

// dial は、つながる途中なら待ってからPCへ接続する。
func (n *Node) dial(to string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(n.ctx, dialWait)
	defer cancel()
	select {
	case <-n.ready:
	case <-ctx.Done():
		return nil, errors.New("Tailscaleへの接続が終わりません")
	}
	return n.srv.Dial(ctx, "tcp", to)
}

// ---- 通信の口の一覧 ----

type hostInterface struct {
	Name  string   `json:"name"`
	Index int      `json:"index"`
	MTU   int      `json:"mtu"`
	Up    bool     `json:"up"`
	Loop  bool     `json:"loop"`
	P2P   bool     `json:"p2p"`
	Multi bool     `json:"multi"`
	Addrs []string `json:"addrs"`
}

func parseInterfaces(text string) ([]netmon.Interface, error) {
	var list []hostInterface
	if err := json.Unmarshal([]byte(text), &list); err != nil {
		return nil, err
	}
	out := make([]netmon.Interface, 0, len(list))
	for _, h := range list {
		i := netmon.Interface{Interface: &net.Interface{Name: h.Name, Index: h.Index, MTU: h.MTU}, AltAddrs: []net.Addr{}}
		for _, f := range []struct {
			on   bool
			flag net.Flags
		}{{h.Up, net.FlagUp | net.FlagRunning}, {h.Loop, net.FlagLoopback}, {h.P2P, net.FlagPointToPoint}, {h.Multi, net.FlagMulticast}} {
			if f.on {
				i.Flags |= f.flag
			}
		}
		for _, a := range h.Addrs {
			if p, err := netip.ParsePrefix(a); err == nil {
				i.AltAddrs = append(i.AltAddrs, &net.IPNet{IP: p.Addr().AsSlice(), Mask: net.CIDRMask(p.Bits(), p.Addr().BitLen())})
			}
		}
		out = append(out, i)
	}
	return out, nil
}
