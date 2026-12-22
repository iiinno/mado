//go:build !linux

package main

import (
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// 命令を動かし、待ち受けを見つけ、止めるまでを、本物の npm と node で通す。
func TestRunScript(t *testing.T) {
	if _, err := exec.LookPath("npm"); err != nil {
		t.Skip("npm がない")
	}
	dir := tempDir(t) + "/プロジェクト が"
	write(t, dir+"/package.json", `{"scripts":{"dev":"node s.js"}}`)
	write(t, dir+"/s.js", `require("http").createServer((q,r)=>r.end("ok")).listen(45173,"127.0.0.1",()=>console.log("\\x1b[32mready\\x1b[0m"))`)
	unit := unitOf(dir, "dev")
	defer stopAll()
	if err := startRun(dir, "dev", unit); err != nil {
		t.Fatal(err)
	}
	var found Port
	for range 60 {
		all, err := listening()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range all {
			if p.Port == 45173 {
				found = p
			}
		}
		if found.Port != 0 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if found.Addr != "127.0.0.1:45173" || !samePath(found.Dir, dir) || found.Unit != unit || !isRunning(unit) {
		t.Fatalf("見つけたもの: %+v (作業フォルダ %q)\n%s", found, dir, runLog(unit))
	}
	if log := runLog(unit); !strings.Contains(log, "ready") || strings.Contains(log, "\x1b") {
		t.Errorf("記録: %q", log)
	}
	if err := stopRun(unit); err != nil {
		t.Fatal(err)
	}
	if _, err := http.Get("http://127.0.0.1:45173/"); err == nil || isRunning(unit) {
		t.Error("止まっていない")
	}
}
