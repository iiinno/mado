package main

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// このPCで動いている開発サーバー(npm run dev など)を見つけ、スマホから開く窓口を割り当てる。
// 開けるのは、自分が起動し、作業フォルダがスマホに見せてよい範囲の中にあるものだけ。

// Port は、待ち受けている1つのポート。
type Port struct {
	Port int    `json:"port"`
	Addr string `json:"addr"`           // つなぐ先
	Dir  string `json:"dir"`            // 起動したフォルダ
	ID   string `json:"id"`             // 起動し直すと変わる印
	Unit string `json:"unit,omitempty"` // mado が動かしたものなら、その名前
}

const portsSocket = "mado-ports.sock"

var runUnit = regexp.MustCompile(runPrefix + `[0-9a-f]+\.service`)

// listening は、自分が起動したプロセスの待ち受けを調べる。
func listening() ([]Port, error) {
	uid := strconv.Itoa(os.Getuid())
	found := map[string]netip.AddrPort{}
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, err := os.ReadFile(f)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for line := range strings.Lines(string(b)) {
			c := strings.Fields(line)
			if len(c) < 10 || c[3] != "0A" || c[7] != uid {
				continue
			}
			if a, ok := parseAddr(c[1]); ok {
				found["socket:["+c[9]+"]"] = a
			}
		}
	}
	var out []Port
	procs, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	for _, p := range procs {
		if _, err := strconv.Atoi(p.Name()); err != nil || len(found) == 0 {
			continue
		}
		dir := "/proc/" + p.Name()
		fds, err := os.ReadDir(dir + "/fd")
		if err != nil {
			continue // ほかの人のプロセスか、調べている間に終わったもの
		}
		for _, fd := range fds {
			name, _ := os.Readlink(dir + "/fd/" + fd.Name())
			a, ok := found[name]
			if !ok {
				continue
			}
			delete(found, name)
			if cwd, err := os.Readlink(dir + "/cwd"); err == nil {
				group, _ := os.ReadFile(dir + "/cgroup")
				out = append(out, Port{Port: int(a.Port()), Addr: a.String(), Dir: cwd, ID: name, Unit: string(runUnit.Find(group))})
			}
		}
	}
	slices.SortFunc(out, func(a, b Port) int { return a.Port - b.Port })
	return out, nil
}

// parseAddr は /proc/net/tcp の「0100007F:1435」を読む。すべてのアドレスで待つものには、PCの中からつなぐ。
func parseAddr(s string) (netip.AddrPort, bool) {
	host, port, _ := strings.Cut(s, ":")
	b, err := hex.DecodeString(host)
	n, err2 := strconv.ParseUint(port, 16, 16)
	if err != nil || err2 != nil || len(b)%4 != 0 {
		return netip.AddrPort{}, false
	}
	for i := 0; i < len(b); i += 4 {
		binary.NativeEndian.PutUint32(b[i:], binary.BigEndian.Uint32(b[i:]))
	}
	a, ok := netip.AddrFromSlice(b)
	switch a = a.Unmap(); {
	case a == netip.IPv4Unspecified():
		a = netip.MustParseAddr("127.0.0.1")
	case a == netip.IPv6Unspecified():
		a = netip.IPv6Loopback()
	}
	return netip.AddrPortFrom(a, uint16(n)), ok
}

// askPorts は、待ち受けの一覧を mado-ports に頼む。サーバー本体は、ほかのプロセスを調べられないように閉じ込めてある。
func askPorts() ([]Port, error) {
	c, err := net.DialTimeout("unix", filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), portsSocket), time.Second)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
		return listening()
	}
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	var out []Port
	return out, json.NewDecoder(c).Decode(&out)
}

// Live は、画面に出す開発サーバー。
type Live struct {
	Port  int    `json:"port"`
	Dir   string `json:"dir"`
	Title string `json:"title,omitempty"`
	Own   string `json:"own,omitempty"` // mado が動かしたものなら、命令の名前。止められる
}

type page struct {
	id, title string
	html      bool
	at        time.Time
}

type Servers struct {
	fence *Fence
	gates []int  // スマホに見せる窓口のポート。1つの窓口が、1つの開発サーバーにつながる
	file  string // 窓口の割り当てを覚えるファイル
	ask   func() ([]Port, error)

	mu    sync.Mutex
	ports map[int]Port
	at    time.Time
	pages map[int]page
	use   map[int]int    // 窓口 → 開発サーバーのポート
	seen  map[int]string // ポート → 前に動いていたフォルダ
}

func newServers(fence *Fence, gates []int, file string, ask func() ([]Port, error)) *Servers {
	v := &Servers{fence: fence, gates: gates, file: file, ask: ask, pages: map[int]page{}, use: map[int]int{}, seen: map[int]string{}}
	if b, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(b, &v.use)
	}
	if b, err := os.ReadFile(v.seenFile()); err == nil {
		_ = json.Unmarshal(b, &v.seen)
	}
	return v
}

var errNoServer = errors.New("動いていません")

// scan は、古くなった一覧を調べ直す。mu を持って呼ぶ。
func (v *Servers) scan(age time.Duration) error {
	if v.ports != nil && time.Since(v.at) < age {
		return nil
	}
	all, err := v.ask()
	if err != nil {
		return fmt.Errorf("動いているサーバーを調べられません: %w", err)
	}
	v.ports, v.at = map[int]Port{}, time.Now()
	for _, p := range all {
		// ホームなどで直接起動したものは、常駐しているアプリであることが多い
		if n, err := v.fence.Resolve(p.Dir); err == nil && !v.fence.isRoot(n.path) && !v.fence.isRoot(n.real) {
			v.ports[p.Port] = p
		}
	}
	return nil
}

// find は、いま開ける開発サーバーを返す。
func (v *Servers) find(port int) (Port, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	// 見つからないときは、起動したばかりかもしれないので、間を置かずに調べ直す
	for _, age := range []time.Duration{5 * time.Second, 700 * time.Millisecond} {
		if err := v.scan(age); err != nil {
			return Port{}, err
		}
		if p, ok := v.ports[port]; ok {
			return p, nil
		}
	}
	return Port{}, fmt.Errorf("localhost:%d は%w", port, errNoServer)
}

// of は、mado が動かしたものが待ち受けているポートを返す。
func (v *Servers) of(unit string) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.scan(700*time.Millisecond) != nil {
		return 0
	}
	for port, p := range v.ports {
		if p.Unit == unit {
			return port
		}
	}
	return 0
}

func ownScript(p Port) string {
	if p.Unit == "" {
		return ""
	}
	for _, x := range scriptsIn(p.Dir) {
		if unitOf(p.Dir, x.Name) == p.Unit {
			return x.Name
		}
	}
	return ""
}

func (v *Servers) seenFile() string { return strings.TrimSuffix(v.file, ".json") + "-seen.json" }

// remember は、開いたサーバーの場所を覚える。
func (v *Servers) remember(port int, dir string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.seen[port] == dir {
		return
	}
	v.seen[port] = dir
	b, _ := json.Marshal(v.seen)
	if err := os.WriteFile(v.seenFile(), b, 0o600); err != nil {
		log.Print(err)
	}
}

// last は、前にそのポートで動いていたフォルダ。止まっているサーバーを、同じ場所で動かし直すために使う。
func (v *Servers) last(port int) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.seen[port]
}

// refresh は、次に聞かれたときに調べ直させる。
func (v *Servers) refresh() {
	v.mu.Lock()
	v.at = time.Time{}
	v.mu.Unlock()
}

// gate は、開発サーバーに窓口を割り当てる。同じサーバーには、なるべく同じ窓口を使い続ける。
func (v *Servers) gate(port int) (int, error) {
	if _, err := v.find(port); err != nil {
		return 0, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	free := 0
	for _, g := range v.gates {
		now := v.use[g]
		if now == port {
			return g, nil
		}
		_, live := v.ports[now]
		if now == 0 && (free == 0 || v.use[free] != 0) || !live && free == 0 {
			free = g
		}
	}
	if free == 0 {
		return 0, fmt.Errorf("同時に開ける開発サーバーは%dつまでです。使っていないものをPCで止めてください", len(v.gates))
	}
	v.use[free] = port
	b, _ := json.Marshal(v.use)
	return free, os.WriteFile(v.file, b, 0o600)
}

// behind は、窓口の先にある開発サーバーのポートを返す。
func (v *Servers) behind(gate int) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.use[gate]
}

// List は、画面を持つサーバーを返す。初めて見るサーバーには、画面があるかを聞く。
func (v *Servers) List(wait time.Duration) []Live {
	v.mu.Lock()
	if len(v.gates) == 0 || v.scan(2*time.Second) != nil {
		v.mu.Unlock()
		return []Live{}
	}
	ports := slices.SortedFunc(maps.Values(v.ports), func(a, b Port) int { return a.Port - b.Port })
	var wg sync.WaitGroup
	for _, p := range ports {
		// ビルド中などで答えなかったものは、少し置いてから聞き直す
		if old, ok := v.pages[p.Port]; ok && old.id == p.ID && (old.html || time.Since(old.at) < 15*time.Second) {
			continue
		}
		v.pages[p.Port] = page{id: p.ID, at: time.Now()}
		wg.Go(func() {
			got := look(p)
			v.mu.Lock()
			v.pages[p.Port] = got
			v.mu.Unlock()
		})
	}
	v.mu.Unlock()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(wait): // 間に合わなかった分は、次に聞かれたときに出す
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	out := []Live{}
	for _, p := range ports {
		if g := v.pages[p.Port]; g.html {
			out = append(out, Live{Port: p.Port, Dir: p.Dir, Title: g.title, Own: ownScript(p)})
		}
	}
	return out
}

var (
	titleTag = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	looker   = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

// look は、トップを読んで、人が見る画面かを確かめる。
func look(p Port) page {
	out := page{id: p.ID, at: time.Now()}
	req, _ := http.NewRequest("GET", "http://"+p.Addr+"/", nil)
	req.Host = "localhost:" + strconv.Itoa(p.Port)
	req.Header.Set("Accept", "text/html")
	res, err := looker.Do(req)
	if err != nil {
		return out
	}
	defer res.Body.Close()
	out.html = res.StatusCode/100 == 3 || res.StatusCode == 200 && strings.HasPrefix(res.Header.Get("Content-Type"), "text/html")
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if m := titleTag.FindSubmatch(b); m != nil && out.html {
		out.title = html.UnescapeString(string(bytes.Join(bytes.Fields(m[1]), []byte(" "))))
	}
	return out
}

// localURL は「http://localhost:5173/about」「localhost:5173」と、それを開くmadoのURLから、ポートとその先を取り出す。
var localURL = regexp.MustCompile(`^(?:https?://(?:[^/]+/)?)?(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\]):(\d{2,5})([/?#]\S*)?$`)

func splitLocal(s string) (port int, rest string, ok bool) {
	m := localURL.FindStringSubmatch(s)
	if m == nil {
		return 0, "", false
	}
	port, _ = strconv.Atoi(m[1])
	return port, m[2], port < 1<<16
}

// localLink は、開発サーバーを開くmadoのURL。/localhost:5173/about の形になる。
func localLink(port int, rest string) string { return "/localhost:" + strconv.Itoa(port) + rest }
