package main

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// 止まっている開発サーバーを、スマホから動かす。動かせるのは package.json に書いてある命令だけで、
// 止められるのは mado が動かしたものだけ。動かし方は、OSごとに pc_*.go に書く。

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
	for d := dir; !isTop(d); d = dirOf(d) {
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

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// scripts は、フォルダの画面に並べる命令。
func (s *Server) scripts(n *Node) []Script {
	out := scriptsIn(n.real)
	if len(out) == 0 {
		return nil
	}
	on := activeRuns()
	for i := range out {
		out[i].On = on(unitOf(n.real, out[i].Name))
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
			if err := stopRun(unit); err != nil {
				log.Print("run: ", err)
				http.Error(w, tr(ja, "止められませんでした。少し待って、もう一度試してください"), http.StatusInternalServerError)
				return
			}
			s.servers.refresh()
		} else if !isRunning(unit) {
			if err := startRun(n.real, in.Name, unit); err != nil {
				log.Print("run: ", err)
				http.Error(w, tr(ja, "動かせませんでした。PCで同じ命令を試すと、理由が分かります"), http.StatusInternalServerError)
				return
			}
			s.servers.refresh()
		}
	}
	out := map[string]any{"on": isRunning(unit), "port": s.servers.of(unit)}
	if out["port"] == 0 {
		out["log"] = runLog(unit)
	}
	sendJSON(w, out)
}
