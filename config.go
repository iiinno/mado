package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// AIが作業に使う隠しフォルダ。このPCにあるものだけを、見せる範囲に入れる。index は、検索と「新しいファイル」にも出すもの
var known = []struct {
	path  string
	index bool
}{
	{"~/.t3/scratch", true}, {"~/.t3/worktrees", true}, {"~/.t3/userdata/attachments", true},
	{"~/.claude/skills", false}, {"~/.claude/plans", false}, {"~/.claude/CLAUDE.md", false}, {"~/.agents", false},
}

// projectDirs は、プロジェクトを並べて置くフォルダによくある名前。
var projectDirs = []string{"Projects", "projects", "プロジェクト", "dev", "code", "src", "repos", "workspace", "ghq", "Developer", "source/repos", "Documents/GitHub"}

// standard は、config.json がないときの設定。
func standard(home string) Config {
	c := Config{
		Listen: "127.0.0.1:4600", Port: 8600, Servers: []int{8601, 8602, 8603, 8604},
		Roots: append([]string{"~"}, tempRoots...), Hidden: []string{}, Index: []string{"~"},
		Skip:    []string{"node_modules", "target", "__pycache__", "site-packages", "~/go"},
		Devices: []string{},
	}
	c.Hidden = append(c.Hidden, tempHidden...)
	for _, k := range known {
		if _, err := os.Stat(expandOne(home, k.path)); err != nil {
			continue
		}
		c.Hidden = append(c.Hidden, k.path)
		if k.index {
			c.Index = append(c.Index, k.path)
		}
	}
	short := func(p string) string {
		if rest, ok := strings.CutPrefix(p, home+"/"); ok {
			return "~/" + rest
		}
		return p
	}
	isDir := func(p string) bool { info, err := os.Stat(p); return err == nil && info.IsDir() }
	place := func(p string) { c.Places = append(c.Places, Place{filepath.Base(p), short(p)}) }

	project := userDir("PROJECTS")
	if project == home || !isDir(project) {
		project = ""
		for _, name := range projectDirs {
			if p := in(home, name); isDir(p) {
				project = trueCase(p)
				break
			}
		}
	}
	if project != "" {
		c.Projects = short(project)
		place(project)
	}
	for _, kind := range []string{"DOCUMENTS", "DOWNLOAD", "PICTURES"} {
		if p := userDir(kind); p != home && isDir(p) {
			place(p)
		}
	}
	c.Places = append(c.Places, Place{tr(cliJa(), "ホーム"), "~"})
	return c
}

// writeConfig は、手で直せるように、使っている設定をファイルに書く。すでにあれば触らない。
func writeConfig(dir, home string) error {
	b, err := json.MarshalIndent(standard(home), "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "config.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}
