package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestWindowsNames(t *testing.T) {
	home := tempDir(t)
	write(t, home+"/p/a.txt", "a")
	write(t, home+"/p/a.pem", "鍵")
	write(t, home+"/AppData/Local/x.txt", "x")
	f := newFence(home+"/mado", &Config{Roots: []string{home}}, home)
	for _, p := range []string{"/p/a.txt", `\\p\\A.TXT`} {
		if n, err := f.Resolve(home + p); err != nil || n.real != home+"/p/a.txt" {
			t.Errorf("%s: %+v %v", p, n, err)
		}
	}
	for _, p := range []string{"/p/a.pem", "/p/a.pem::$DATA", "/p/a.txt:b", "/p/a.pem.", "/p/a.pem ", "/p/NUL", "/p/con.txt", "/AppData/Local/x.txt", "/appdata/Local/x.txt"} {
		if _, err := f.Resolve(home + p); err == nil {
			t.Errorf("%s が読める", p)
		}
	}
	// 別の名前の入り口(ジャンクション)を作っても、行き先で判断する
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.FromSlash(home+"/p/door"), filepath.FromSlash(home+"/AppData")).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	if _, err := f.Resolve(home + "/p/door/Local/x.txt"); err == nil {
		t.Error("ジャンクションから読める")
	}
	if out, err := exec.Command("cmd", "/c", "for", "%I", "in", "("+filepath.FromSlash(home)+")", "do", "@echo", "%~sI").Output(); err == nil {
		t.Logf("短い名前: %s", out)
	}
}
