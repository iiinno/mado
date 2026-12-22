package main

import (
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Names は、ファイルの場所と短いURLを対応させる。web/util.js の urlOf と pathOf も同じ決まりで動く。
//
//	/mado/web/app.js:300   プロジェクトのフォルダの中(projects からの相対パス)
//	/~/ドキュメント/a.md    ホームの中
//	/f/tmp/a.log           それ以外(絶対パス)
//	/localhost:5173/about  このPCで動いている開発サーバー。ファイルではないので localLink が作る
type Names struct{ home, projects string }

// サーバーが自分で使う名前。同じ名前のプロジェクトは /~/ の形で表す。
var (
	served = []string{"a", "v", "api", "raw", "view", "thumb", "sw.js", "manifest.webmanifest", "mado.apk", "favicon.ico", "pc"}
	taken  = append([]string{"f", "share", "settings", "localhost", "ai", "~"}, served...)
)

func under(dir, p string) (string, bool) {
	return strings.TrimPrefix(strings.TrimPrefix(p, dir), "/"), within(p, dir)
}

// escape の結果に生の : は残らないので、末尾の :300 はいつも行番号と読める。
func escape(p string) string {
	return strings.ReplaceAll((&url.URL{Path: "/" + p}).EscapedPath()[1:], ":", "%3A")
}

func (n Names) URL(abs string, line int) string {
	out := "/f" + escape(abs)
	if rest, ok := under(n.home, abs); ok {
		out = strings.TrimSuffix("/~/"+escape(rest), "/")
	}
	if n.projects != "" {
		rest, ok := under(n.projects, abs)
		first, _, _ := strings.Cut(rest, "/")
		if ok && rest != "" && !slices.Contains(taken, first) {
			out = "/" + escape(rest)
		}
	}
	if line > 0 {
		out += ":" + strconv.Itoa(line)
	}
	return out
}

// link は文書の中のリンク用。frag が L300 なら行番号、それ以外は見出しとして付ける。
func (n Names) link(path, frag string) string {
	if line, err := strconv.Atoi(strings.TrimPrefix(frag, "L")); err == nil && strings.HasPrefix(frag, "L") {
		return n.URL(path, line)
	}
	if frag != "" {
		frag = "#" + url.PathEscape(frag)
	}
	return n.URL(path, 0) + frag
}

var lineTail = regexp.MustCompile(`:(\d+)$`)

// Path は URL の逆。escaped は符号化されたままのパス。
func (n Names) Path(escaped string) (string, int) {
	line := 0
	if m := lineTail.FindStringSubmatch(escaped); m != nil {
		line, _ = strconv.Atoi(m[1])
		escaped = strings.TrimSuffix(escaped, m[0])
	}
	p, err := url.PathUnescape(escaped)
	if err != nil {
		return "", 0
	}
	first, rest, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
	switch {
	case first == "f":
		return filepath.Clean("/" + rest), line
	case first == "~":
		return filepath.Join(n.home, rest), line
	case first == "" || n.projects == "" || slices.Contains(taken, first):
		return "", 0
	}
	return filepath.Join(n.projects, first, rest), line
}
