package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Linuxでは、起動と監視を systemd に任せる。サーバー本体は読み取り専用で閉じ込め、外で動かすものも systemd に頼む。

var (
	privateHome []string
	tempRoots   = []string{"/tmp"}
	tempHidden  []string
)

const exeExt = ""

func realPath(p string) (string, error) { return filepath.EvalSymlinks(p) }

func trueCase(p string) string { return p }

func plainPath(string) bool { return true }

func bundle(string) bool { return false }

// statIn は、フォルダの記述子から直接調べる。長いパスを毎回たどらずに済む。
func statIn(f *os.File, d fs.DirEntry) (mtime, size int64, ok bool) {
	var st unix.Stat_t
	err := unix.Fstatat(int(f.Fd()), d.Name(), &st, unix.AT_SYMLINK_NOFOLLOW)
	return st.Mtim.Nano() / 1e6, st.Size, err == nil
}

func osLang() string { return "" }

func cleanUpOnExit() {}

// userDir は、言語によって名前の変わる「ドキュメント」などの場所を返す。知らない種類にはホームが返る。
func userDir(kind string) string {
	out, err := exec.Command("xdg-user-dir", kind).Output()
	if err != nil {
		return ""
	}
	return filepath.Clean(strings.TrimSpace(string(out)))
}

// ---- Tailscale ----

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

func tailscaleStatus(ctx context.Context, out any) error {
	return localAPI(ctx, "status?peers=false", out)
}

func tailscaleWhois(ctx context.Context, ip string, out any) error {
	return localAPI(ctx, "whois?addr="+url.QueryEscape(ip), out)
}

func tailscaleBin() (string, error) { return exec.LookPath("tailscale") }

func needStart(ja bool) string {
	return tr(ja, "Tailscaleが動いていません。sudo systemctl enable --now tailscaled のあと、もう一度実行してください (%w)")
}

func needLogin(ja bool) string {
	return tr(ja, "Tailscaleにログインしていません。sudo tailscale up のあと、もう一度実行してください")
}

// ---- 開発サーバー ----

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
	return connectable(netip.AddrPortFrom(a, uint16(n))), ok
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

// ---- 命令とブラウザ ----

func systemctl(args ...string) (string, error) {
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	out, err := exec.CommandContext(ctx, "systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func isRunning(unit string) bool {
	_, err := systemctl("is-active", "--quiet", unit)
	return err == nil
}

// activeRuns は、動いている命令かを答える関数を返す。
func activeRuns() func(unit string) bool {
	list, _ := systemctl("list-units", runPrefix+"*", "--state=active", "--plain", "--no-legend")
	return func(unit string) bool { return strings.Contains(list, unit) }
}

func stopRun(unit string) error {
	if out, err := systemctl("stop", unit); err != nil {
		return errors.New(cmpOr(out, err.Error()))
	}
	return nil
}

func runLog(unit string) string {
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	out, _ := exec.CommandContext(ctx, "journalctl", "--user", "_SYSTEMD_USER_UNIT="+unit, "-n", "60", "-o", "cat", "--no-pager").Output()
	return strings.TrimSpace(ansi.ReplaceAllString(string(out), ""))
}

func startRun(dir, script, unit string) error {
	_, _ = systemctl("reset-failed", unit)
	args := []string{"--user", "--collect", "--quiet", "--unit=" + unit, "--working-directory=" + dir, "--description=mado: " + filepath.Base(dir) + " " + script, "--setenv=BROWSER=none"}
	out, err := exec.Command("systemd-run", append(args, viaShell(cmpOr(os.Getenv("SHELL"), "/bin/sh"), "-lc", manager(dir), script).Args...)...).CombinedOutput()
	if err != nil {
		return errors.New(cmpOr(strings.TrimSpace(string(out)), err.Error()))
	}
	return nil
}

func findTool(name string) (string, error) { return exec.LookPath(name) }

func browsers() []string {
	return []string{"chromium", "google-chrome-stable", "google-chrome", "brave", "brave-browser", "microsoft-edge", "microsoft-edge-stable"}
}

// confined は、使える量を決めて動かす。
func confined(name string, args ...string) ([]byte, error) {
	return exec.Command("systemd-run", append([]string{"--user", "--wait", "--pipe", "--collect", "--quiet",
		"-p", "UnsetEnvironment=LD_PRELOAD", "-p", "RuntimeMaxSec=12", "-p", "MemoryMax=700M", "-p", "Nice=15", "-p", "CPUQuota=200%", name}, args...)...).CombinedOutput()
}

// ---- 導入 ----

const madoUnit = `# mado setup が書いたファイル
[Unit]
Description=mado (スマホ用ファイルビューア)
After=network.target

[Service]
ExecStart="{{DIR}}/bin/mado" serve
Restart=on-failure
RestartSec=2
Nice=5
MemoryMax=1G
NoNewPrivileges=yes
ProtectSystem=strict
ReadOnlyPaths=%h
ReadWritePaths="{{DIR}}/data"

[Install]
WantedBy=default.target
`

// サーバー本体は閉じ込めてあり、ほかのプロセスを調べられない。待ち受けの一覧だけを、聞かれたときに答える小さな係を別に置く
const portsSocketUnit = `# mado setup が書いたファイル
[Unit]
Description=mado (動いている開発サーバーの一覧)

[Socket]
ListenStream=%t/` + portsSocket + `
SocketMode=0600
Accept=yes

[Install]
WantedBy=sockets.target
`

const portsUnit = `# mado setup が書いたファイル
[Unit]
Description=mado (動いている開発サーバーの一覧)

[Service]
ExecStart="{{DIR}}/bin/mado" ports
StandardInput=null
StandardOutput=socket
NoNewPrivileges=yes
`

func installService(dir string) error {
	conf, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o700); err != nil {
		return err
	}
	units := filepath.Join(conf, "systemd", "user")
	if err := os.MkdirAll(units, 0o755); err != nil {
		return err
	}
	for name, body := range map[string]string{"mado.service": madoUnit, "mado-ports.socket": portsSocketUnit, "mado-ports@.service": portsUnit} {
		path := filepath.Join(units, name)
		// 以前の版は、リポジトリの中のファイルへのリンクを置いていた
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.WriteFile(path, []byte(strings.ReplaceAll(body, "{{DIR}}", strings.ReplaceAll(dir, "%", "%%"))), 0o644); err != nil {
			return err
		}
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", "mado", "mado-ports.socket"}, {"restart", "mado-ports.socket", "mado"}} {
		if _, err := run("systemctl", append([]string{"--user"}, args...)...); err != nil {
			return err
		}
	}
	return nil
}

func removeService() error {
	if _, err := systemctl("disable", "--now", "mado", "mado-ports.socket"); err != nil {
		return err
	}
	conf, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	for _, name := range []string{"mado.service", "mado-ports.socket", "mado-ports@.service"} {
		if err := os.Remove(filepath.Join(conf, "systemd", "user", name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	_, err = systemctl("daemon-reload")
	return err
}

func whyDown(string) string { return "journalctl --user -u mado -n 20" }
