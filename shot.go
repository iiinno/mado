package main

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// HTMLの見た目を、PCのブラウザで撮って小さな画像にする。スマホで動かさずに、できたものを並べて見せるため。
// ブラウザは重いので、閉じ込めてあるこのサーバーの外で、使える量を決めて動かす。

var browser = sync.OnceValue(func() string {
	for _, name := range []string{"chromium", "google-chrome-stable", "google-chrome", "brave", "brave-browser", "microsoft-edge", "microsoft-edge-stable"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
})

var errNoTool = errors.New("絵を作る道具(ブラウザか ffmpeg)がPCにありません")

func (s *Server) shoot(n *Node, dst string) error {
	if browser() == "" || s.listen == "" {
		return errNoTool
	}
	page, note := s.sitePage(n, false)
	if page == nil {
		return errors.New(note)
	}
	tmp, err := os.MkdirTemp(s.data, "shot-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	png := filepath.Join(tmp, "a.png")
	out, err := exec.Command("systemd-run", "--user", "--wait", "--pipe", "--collect", "--quiet",
		"-p", "UnsetEnvironment=LD_PRELOAD", "-p", "RuntimeMaxSec=12", "-p", "MemoryMax=700M", "-p", "Nice=15", "-p", "CPUQuota=200%",
		browser(), "--headless=new", "--incognito", "--disable-gpu", "--no-first-run", "--hide-scrollbars", "--mute-audio",
		"--disable-extensions", "--disable-component-update", "--disable-background-networking", "--disable-sync",
		"--window-size=500,640", "--virtual-time-budget=3000", "--user-data-dir="+filepath.Join(tmp, "p"), "--screenshot="+png,
		"http://"+s.listen+s.viewURL(page)+"?mado=shot").CombinedOutput()
	if err != nil {
		return errors.New(oneLine(string(out), 300))
	}
	return makeThumb(png, dst)
}

// Once は、同じものを同時に頼まれても1回だけ、全体でも1つずつ行う。うまくいかなかったものは、しばらく試さない。
type Once struct {
	mu   sync.Mutex
	fail map[string]time.Time
}

func (o *Once) once(dst string, f func() error) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	if time.Since(o.fail[dst]) < 10*time.Minute {
		return errNoTool
	}
	err := f()
	if err != nil {
		if o.fail == nil {
			o.fail = map[string]time.Time{}
		}
		o.fail[dst] = time.Now()
		if !errors.Is(err, errNoTool) {
			log.Printf("撮影: %v", err)
		}
	}
	return err
}

// sweep は、30日使っていない小さな画像を消す。
func (s *Server) sweep() {
	dir := filepath.Join(s.data, "thumbs")
	list, _ := os.ReadDir(dir)
	for _, d := range list {
		if info, err := d.Info(); err == nil && time.Since(info.ModTime()) > 30*24*time.Hour {
			os.Remove(filepath.Join(dir, d.Name()))
		}
	}
}
