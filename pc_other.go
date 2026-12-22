//go:build !linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// macOSとWindowsでは、package.json の命令をサーバーが自分で動かす。サーバーを止めると、動かしたものも終わる。

// job は、mado が動かした1つの命令。
type job struct {
	*group
	mu   sync.Mutex
	tail []byte
	done chan struct{}
}

func (j *job) Write(b []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.tail = append(j.tail, b...)
	j.tail = bytes.Clone(j.tail[max(0, len(j.tail)-16<<10):])
	return len(b), nil
}

func (j *job) on() bool {
	select {
	case <-j.done:
		return false
	default:
		return true
	}
}

var jobs = struct {
	sync.Mutex
	m map[string]*job
}{m: map[string]*job{}}

func jobOf(unit string) *job {
	jobs.Lock()
	defer jobs.Unlock()
	return jobs.m[unit]
}

func isRunning(unit string) bool { j := jobOf(unit); return j != nil && j.on() }

func activeRuns() func(unit string) bool { return isRunning }

func startRun(dir, script, unit string) error {
	cmd, err := scriptCommand(manager(dir), script)
	if err != nil {
		return err
	}
	j := &job{done: make(chan struct{})}
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, j, j
	cmd.Env = append(os.Environ(), "BROWSER=none")
	cmd.WaitDelay = 3 * time.Second
	if j.group, err = spawn(cmd); err != nil {
		return err
	}
	jobs.Lock()
	jobs.m[unit] = j
	jobs.Unlock()
	go func() {
		_ = cmd.Wait()
		j.kill() // 裏に残った子も終わらせる
		close(j.done)
	}()
	return nil
}

func stopRun(unit string) error {
	j := jobOf(unit)
	if j == nil || !j.on() {
		return nil
	}
	j.stop()
	select {
	case <-j.done:
		return nil
	case <-time.After(4 * time.Second):
		j.kill()
	}
	select {
	case <-j.done:
		return nil
	case <-time.After(4 * time.Second):
		return errors.New("終わりません: " + unit)
	}
}

func stopAll() {
	jobs.Lock()
	defer jobs.Unlock()
	for _, j := range jobs.m {
		if j.on() {
			j.kill()
		}
	}
}

func runLog(unit string) string {
	j := jobOf(unit)
	if j == nil {
		return ""
	}
	j.mu.Lock()
	text := strings.ReplaceAll(ansi.ReplaceAllString(string(j.tail), ""), "\r\n", "\n")
	j.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(strings.ToValidUTF8(text, "")), "\n")
	return strings.Join(lines[max(0, len(lines)-60):], "\n")
}

// unitWith は、そのプロセスが属する命令の名前を返す。
func unitWith(pid int) string {
	jobs.Lock()
	defer jobs.Unlock()
	for unit, j := range jobs.m {
		if j.on() && j.has(pid) {
			return unit
		}
	}
	return ""
}

// サーバーを閉じ込めていないので、自分で調べられる。
func askPorts() ([]Port, error) { return listening() }

func confined(name string, args ...string) ([]byte, error) {
	var out bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &out, &out, time.Second
	g, err := spawn(cmd)
	if err != nil {
		return nil, err
	}
	late := time.AfterFunc(40*time.Second, g.kill) // macOSは、ブラウザを初めて開くときに中身を確かめるので遅い
	defer late.Stop()
	err = cmd.Wait()
	g.kill()
	return out.Bytes(), err
}

// ---- Tailscale ----
// アプリ版のTailscaleは、つなぎ方が入れ方によって違う。どれにも付いているコマンドに聞く。

func askTailscale(ctx context.Context, out any, args ...string) error {
	bin, err := tailscaleBin()
	if err != nil {
		return err
	}
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	var note bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stderr = &note
	b, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("tailscale %s: %w %s", args[0], err, oneLine(note.String(), 200))
	}
	return json.Unmarshal(b, out)
}

func tailscaleStatus(ctx context.Context, out any) error {
	return askTailscale(ctx, out, "status", "--json", "--peers=false")
}

func tailscaleWhois(ctx context.Context, ip string, out any) error {
	return askTailscale(ctx, out, "whois", "--json", ip)
}

func tailscaleBin() (string, error) { return findTool("tailscale") }

// findTool は、PATH に加えて、アプリや Homebrew が置く場所も探す。ログイン時に始まるサーバーの PATH は短い。
func findTool(name string) (string, error) {
	p, err := exec.LookPath(name)
	if err == nil {
		return p, nil
	}
	for _, p := range toolPlaces(name) {
		if isFile(p) {
			return p, nil
		}
	}
	return "", err
}

func needStart(ja bool) string {
	return tr(ja, "Tailscaleが動いていません。Tailscaleのアプリを開き、つながってから、もう一度実行してください (%w)")
}

func needLogin(ja bool) string {
	return tr(ja, "Tailscaleにログインしていません。Tailscaleのアプリでログインしてから、もう一度実行してください")
}
