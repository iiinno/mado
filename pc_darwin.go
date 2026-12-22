package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

var (
	privateHome = []string{"Library"}
	tempRoots   = []string{"/tmp"}
	tempHidden  []string
)

const exeExt = ""

// アプリ版のTailscaleは、これがないと画面のほうを開くことがある
func init() { os.Setenv("TAILSCALE_BE_CLI", "1") }

func realPath(p string) (string, error) { return filepath.EvalSymlinks(p) }

func plainPath(string) bool { return true }

// trueCase は、最後の名前の大文字と小文字を、フォルダに記録された綴りにそろえる。
func trueCase(p string) string {
	list, _ := os.ReadDir(dirOf(p))
	for _, d := range list {
		if samePath(d.Name(), filepath.Base(p)) {
			return in(dirOf(p), d.Name())
		}
	}
	return p
}

// bundle は、1つのファイルのように扱われるフォルダ。中は検索に出さない。
func bundle(name string) bool {
	switch extOf(name) {
	case "app", "framework", "photoslibrary", "musiclibrary", "tvlibrary", "imovielibrary", "fcpbundle", "logicx", "band":
		return true
	}
	return false
}

func statIn(f *os.File, d fs.DirEntry) (mtime, size int64, ok bool) {
	var st unix.Stat_t
	err := unix.Fstatat(int(f.Fd()), d.Name(), &st, unix.AT_SYMLINK_NOFOLLOW)
	return st.Mtim.Nano() / 1e6, st.Size, err == nil
}

func osLang() string {
	out, _ := exec.Command("/usr/bin/defaults", "read", "-g", "AppleLocale").Output()
	return string(out)
}

func userDir(kind string) string {
	home, err := homeDir()
	name := map[string]string{"DOCUMENTS": "Documents", "DOWNLOAD": "Downloads", "PICTURES": "Pictures"}[kind]
	if err != nil || name == "" {
		return ""
	}
	return in(home, name)
}

func toolPlaces(name string) []string {
	out := []string{"/usr/local/bin/" + name, "/opt/homebrew/bin/" + name}
	if name == "tailscale" {
		out = append(out, "/Applications/Tailscale.app/Contents/MacOS/Tailscale")
	}
	return out
}

func browsers() (out []string) {
	for _, dir := range []string{"/Applications", os.Getenv("HOME") + "/Applications"} {
		for _, name := range []string{"Google Chrome", "Chromium", "Brave Browser", "Microsoft Edge"} {
			out = append(out, dir+"/"+name+".app/Contents/MacOS/"+name)
		}
	}
	return out
}

// ---- 動かしているもの ----

// group は、命令から始まったプロセスのまとまり。
type group struct{ id int }

func spawn(cmd *exec.Cmd) (*group, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &group{cmd.Process.Pid}, nil
}

func (g *group) stop() { _ = syscall.Kill(-g.id, syscall.SIGTERM) }
func (g *group) kill() { _ = syscall.Kill(-g.id, syscall.SIGKILL) }
func (g *group) has(pid int) bool {
	id, err := syscall.Getpgid(pid)
	return err == nil && id == g.id
}

// scriptCommand は、~/.zshrc で用意した node も使えるように、対話用の設定まで読ませる。
func scriptCommand(manager, script string) (*exec.Cmd, error) {
	return viaShell(cmpOr(os.Getenv("SHELL"), "/bin/zsh"), "-ilc", manager, script), nil
}

func cleanUpOnExit() {
	end := make(chan os.Signal, 1)
	signal.Notify(end, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-end
		stopAll()
		os.Exit(0)
	}()
}

// listening は、自分が起動したプロセスの待ち受けを調べる。
func listening() ([]Port, error) {
	out, err := exec.Command("/usr/sbin/lsof", "-nP", "-a", "-u", strconv.Itoa(os.Getuid()), "-iTCP", "-sTCP:LISTEN", "-Fpn").Output()
	if err != nil && len(out) == 0 {
		var none *exec.ExitError
		if errors.As(err, &none) { // 1つもないときも、失敗として返る
			return nil, nil
		}
		return nil, err
	}
	return lsofPorts(string(out), cwdOf), nil
}

// lsofPorts は lsof -Fpn の出力を読む。p で始まる行がプロセス、n で始まる行がその待ち受けになる。
func lsofPorts(text string, cwd func(pid int) string) []Port {
	var out []Port
	pid, dir := 0, ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "p"):
			pid, _ = strconv.Atoi(line[1:])
			dir = cwd(pid)
		case strings.HasPrefix(line, "n") && dir != "":
			a, err := netip.ParseAddrPort(strings.Replace(line[1:], "*", "127.0.0.1", 1))
			if err != nil {
				continue
			}
			out = append(out, Port{Port: int(a.Port()), Addr: connectable(a).String(), Dir: dir, ID: fmt.Sprintf("%d:%d", pid, a.Port()), Unit: unitWith(pid)})
		}
	}
	slices.SortStableFunc(out, func(a, b Port) int { return a.Port - b.Port })
	return slices.CompactFunc(out, func(a, b Port) bool { return a.Port == b.Port })
}

// cwdOf は、プロセスの作業フォルダを、カーネルに直接聞く(proc_pidinfo の PROC_PIDVNODEPATHINFO)。
func cwdOf(pid int) string {
	const callPidInfo, vnodePathInfo, infoSize, pathMax = 2, 9, 152, 1024
	var buf [2 * (infoSize + pathMax)]byte
	n, _, errno := syscall.Syscall6(unix.SYS_PROC_INFO, callPidInfo, uintptr(pid), vnodePathInfo, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if errno != 0 || int(n) < infoSize+pathMax {
		return ""
	}
	path, _, _ := bytes.Cut(buf[infoSize:infoSize+pathMax], []byte{0})
	return string(path)
}

// ---- 導入 ----

const agentName = "jp.mado"

func agentFile() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", agentName+".plist"), err
}

func domain() string { return "gui/" + strconv.Itoa(os.Getuid()) }

func plist(dir string) string {
	text := func(s string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(s))
		return "<string>" + b.String() + "</string>"
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- mado setup が書いたファイル -->
<plist version="1.0"><dict>
<key>Label</key>` + text(agentName) + `
<key>ProgramArguments</key><array>` + text(program(dir)) + text("serve") + `</array>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><true/>
<key>ThrottleInterval</key><integer>2</integer>
<key>Nice</key><integer>5</integer>
<key>StandardErrorPath</key>` + text(logFile(dir)) + `
</dict></plist>
`
}

func logFile(dir string) string { return filepath.Join(dir, "data", "mado.log") }

func installService(dir string) error {
	file, err := agentFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(plist(dir)), 0o644); err != nil {
		return err
	}
	_, _ = run("launchctl", "bootout", domain()+"/"+agentName)
	_, _ = run("launchctl", "enable", domain()+"/"+agentName)
	for range 20 { // 前のものが終わるまでは、受け付けてもらえない
		if _, err = run("launchctl", "bootstrap", domain(), file); err == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err == nil {
		fmt.Print(tr(cliJa(), "- 「書類」などのフォルダを開く許可を求められたら、「許可」を選んでください。断ったフォルダは、スマホからも見られません\n"))
	}
	return err
}

func removeService() error {
	file, err := agentFile()
	if err != nil {
		return err
	}
	_, _ = run("launchctl", "bootout", domain()+"/"+agentName)
	if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func whyDown(dir string) string { return "tail " + strconv.Quote(logFile(dir)) }
