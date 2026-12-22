package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// 止まっている開発サーバーを、スマホから動かす。動かせるのは package.json に書いてある命令だけで、
// 止められるのは mado が動かしたものだけ。閉じ込めてあるこのサーバーの外で動かすため、systemd に頼む。

const runPrefix = "mado-run-"

type Script struct {
	Name string `json:"name"`
	Cmd  string `json:"cmd"`
	On   bool   `json:"on"`
}

var servesFirst = []string{"dev", "start", "serve", "preview", "storybook"}

func scriptsIn(dir string) []Script {
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil
	}
	var p struct{ Scripts map[string]string }
	if json.Unmarshal(b, &p) != nil {
		return nil
	}
	rank := func(s Script) int {
		if i := slices.Index(servesFirst, s.Name); i >= 0 {
			return i
		}
		return len(servesFirst)
	}
	var out []Script
	for name, cmd := range p.Scripts {
		out = append(out, Script{Name: name, Cmd: cmd})
	}
	slices.SortFunc(out, func(a, b Script) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// manager は、そのフォルダで使っている道具。目印のファイルは、上のフォルダに1つだけ置くことがある。
func manager(dir string) string {
	for d := dir; d != "/" && d != "."; d = filepath.Dir(d) {
		for _, m := range [][2]string{{"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}, {"bun.lock", "bun"}, {"bun.lockb", "bun"}, {"package-lock.json", "npm"}} {
			if isFile(filepath.Join(d, m[0])) {
				return m[1]
			}
		}
	}
	return "npm"
}

func unitOf(dir, script string) string {
	h := fnv.New64a()
	fmt.Fprint(h, dir, "\x00", script)
	return fmt.Sprintf("%s%x.service", runPrefix, h.Sum64())
}

func systemctl(args ...string) (string, error) {
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	out, err := exec.CommandContext(ctx, "systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func running(unit string) bool { _, err := systemctl("is-active", "--quiet", unit); return err == nil }

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

func runLog(unit string) string {
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	out, _ := exec.CommandContext(ctx, "journalctl", "--user", "_SYSTEMD_USER_UNIT="+unit, "-n", "60", "-o", "cat", "--no-pager").Output()
	return strings.TrimSpace(ansi.ReplaceAllString(string(out), ""))
}

// scripts は、フォルダの画面に並べる命令。
func (s *Server) scripts(n *Node) []Script {
	out := scriptsIn(n.real)
	if len(out) == 0 {
		return nil
	}
	list, _ := systemctl("list-units", runPrefix+"*", "--state=active", "--plain", "--no-legend")
	for i := range out {
		out[i].On = strings.Contains(list, unitOf(n.real, out[i].Name))
	}
	return out
}

// handleRun は、GET で様子を答え、POST で動かすか止める。
func (s *Server) handleRun(w http.ResponseWriter, r *http.Request) {
	in := struct {
		Dir, Name string
		Stop      bool
	}{Dir: r.URL.Query().Get("dir"), Name: r.URL.Query().Get("name")}
	if r.Method == "POST" && !readBody(w, r, 16<<10, &in) {
		return
	}
	if p := r.URL.Query().Get("port"); p != "" { // 止まっているサーバーを、前と同じ場所で動かすとき
		port, _ := strconv.Atoi(p)
		in.Dir = s.servers.last(port)
	}
	ja := reqJa(r)
	n, err := s.fence.Resolve(in.Dir)
	if err != nil {
		fail(w, r, err)
		return
	}
	if r.Method == "GET" && in.Name == "" {
		sendJSON(w, map[string]any{"dir": n.path, "scripts": s.scripts(n)})
		return
	}
	if !slices.ContainsFunc(scriptsIn(n.real), func(x Script) bool { return x.Name == in.Name }) {
		http.Error(w, trf(ja, "package.json に「%s」という命令はありません", in.Name), http.StatusNotFound)
		return
	}
	unit := unitOf(n.real, in.Name)
	if r.Method == "POST" {
		if in.Stop {
			if out, err := systemctl("stop", unit); err != nil {
				log.Print("run: ", out)
				http.Error(w, tr(ja, "止められませんでした。少し待って、もう一度試してください"), http.StatusInternalServerError)
				return
			}
			s.servers.refresh()
		} else if !running(unit) {
			if err := start(n.real, in.Name, unit); err != nil {
				log.Print("run: ", err)
				http.Error(w, tr(ja, "動かせませんでした。PCで同じ命令を試すと、理由が分かります"), http.StatusInternalServerError)
				return
			}
			s.servers.refresh()
		}
	}
	out := map[string]any{"on": running(unit), "port": s.servers.of(unit)}
	if out["port"] == 0 {
		out["log"] = runLog(unit)
	}
	sendJSON(w, out)
}

func start(dir, script, unit string) error {
	shell := cmpOr(os.Getenv("SHELL"), "/bin/sh")
	_, _ = systemctl("reset-failed", unit)
	// 端末を開いたときと同じ PATH で動かすため、ログインシェルを通す。命令の名前は引数として渡し、シェルには解釈させない
	out, err := exec.Command("systemd-run", "--user", "--collect", "--quiet", "--unit="+unit, "--working-directory="+dir, "--description=mado: "+filepath.Base(dir)+" "+script,
		"--setenv=BROWSER=none", shell, "-lc", `exec "$0" run "$1"`, manager(dir), script).CombinedOutput()
	if err != nil {
		return errors.New(cmpOr(strings.TrimSpace(string(out)), err.Error()))
	}
	return nil
}
