package main

import (
	"html"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// トップ画面の「できたもの」。人が見るための文書・画面・画像は1つずつ中身ごと並べ、コードはプロジェクトごとに1行にまとめる。

type Made struct {
	Hit
	Title string `json:"title,omitempty"` // 文書の題名
	Text  string `json:"text,omitempty"`  // 書き出し
	In    string `json:"in,omitempty"`    // プロジェクト
}

type Coded struct {
	Path  string   `json:"p"`
	Time  int64    `json:"t"`
	Count int      `json:"n"`
	Names []string `json:"names"`
}

// 道具が作り直すだけの置き場。人に見せるために作ったものではない。
var built = map[string]bool{"build": true, "dist": true, "out": true, "target": true, "coverage": true, "vendor": true, "reports": true, "test-results": true, "playwright-report": true, "bin": true, "obj": true, "htmlcov": true, "_site": true, "public": false}

// 機械が付けた名前。貼り付けた画像の控えなどで、人に見せるために作ったものではない。
var machineName = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-`)

// アプリのアイコンを大きさ違いで書き出したもの。1つ直すたびに何枚もできる
var appIcon = regexp.MustCompile(`(?i)^(icon|favicon|apple-touch-icon|android-chrome|maskable)[-_@.0-9x]*(maskable)?[-_@.0-9x]*\.(png|webp|ico|svg)$`)

const bulk = 25 // 1秒にこれだけ書かれたら、人に見せるために作ったものではない

func inBuilt(dir string) bool {
	for part := range strings.SplitSeq(dir, "/") {
		if built[part] || strings.HasSuffix(part, ".egg-info") {
			return true
		}
	}
	return false
}

func (s *Snapshot) Made(limit int, days int) (made []Made, code []Coded) {
	cutoff := time.Now().AddDate(0, 0, -days).UnixMilli()
	skip := make([]bool, len(s.dirs))
	for i, d := range s.dirs {
		skip[i] = inBuilt(d)
	}
	// 作業ツリーを作る、枝を切り替える、展開する、といった操作は、中身の古いファイルにも今の時刻を付ける。
	// 1つのプロジェクトで同じ1秒に何十個も書かれていたら、作ったものではなく写したものとみなす。
	type second struct {
		in string
		at int64
	}
	wrote := map[second]int{}
	for i := range s.entries {
		if e := &s.entries[i]; !e.isDir && e.mtime >= cutoff && !skip[e.dir] {
			wrote[second{s.within[e.dir], e.mtime / 1000}]++
		}
	}
	copied := func(e *Entry) bool {
		in, at := s.within[e.dir], e.mtime/1000
		return max(wrote[second{in, at - 1}], wrote[second{in, at}], wrote[second{in, at + 1}]) >= bulk
	}
	var pages []*Entry
	proj := map[string]*Coded{}
	for i := range s.entries {
		e := &s.entries[i]
		if e.isDir || e.mtime < cutoff || skip[e.dir] || generated(e.name) || machineName.MatchString(e.name) || appIcon.MatchString(e.name) || copied(e) {
			continue
		}
		switch kindOf(e.name) {
		case KMd, KHTML, KImage, KVideo, KAudio, KPDF, KTable:
			pages = append(pages, e)
		case KCode:
			in := s.within[e.dir]
			if in == "" {
				continue
			}
			c := proj[in]
			if c == nil {
				c = &Coded{Path: in}
				proj[in] = c
			}
			c.Count++
			if e.mtime > c.Time {
				c.Time = e.mtime
			}
			c.Names = append(c.Names, e.name)
		}
	}
	slices.SortFunc(pages, func(a, b *Entry) int { return int(max(-1, min(1, b.mtime-a.mtime))) })
	at := map[int32]int{} // 同じフォルダのものは1枚にまとめ、残りは件数で示す
	for _, e := range pages {
		if i, ok := at[e.dir]; ok && len(made) > i {
			made[i].More++
			continue
		}
		if len(made) == limit {
			continue
		}
		at[e.dir] = len(made)
		made = append(made, Made{Hit: s.hit(e), In: s.within[e.dir]})
	}
	for _, c := range proj {
		slices.Sort(c.Names)
		c.Names = c.Names[:min(len(c.Names), 3)]
		code = append(code, *c)
	}
	slices.SortFunc(code, func(a, b Coded) int { return int(max(-1, min(1, b.Time-a.Time))) })
	return made, code[:min(len(code), 5)]
}

var (
	peeks    sync.Map // パス+時刻 → 題名と書き出し
	mdMark   = regexp.MustCompile("(?m)^[ \t]*(?:[-*+>]|\\d+\\.|\\|)[ \t]*|[*_`|]|!?\\[([^\\]]*)\\]\\([^)]*\\)")
	mdHead   = regexp.MustCompile(`(?m)^#{1,3}[ \t]+(.+?)[ \t#]*$`)
	mdSkip   = regexp.MustCompile("(?ms)\\A---\n.*?\n---\n|^```.*?^```|<!--.*?-->|<[^>]+>")
	anyTitle = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
)

// peek は、文書の題名と書き出しを読む。先頭だけを読み、結果は覚えておく。
func (s *Server) peek(m *Made) {
	if m.Kind != KMd && m.Kind != KHTML {
		return
	}
	type got struct{ title, text string }
	key := m.Path + "\x00" + time.UnixMilli(m.Time).String()
	if v, ok := peeks.Load(key); ok {
		m.Title, m.Text = v.(got).title, v.(got).text
		return
	}
	n, err := s.fence.Resolve(m.Path)
	if err != nil {
		return
	}
	f, err := os.Open(n.real)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 8<<10))
	src, ok := decodeText(b)
	if !ok {
		return
	}
	var g got
	if m.Kind == KHTML {
		if t := anyTitle.FindStringSubmatch(src); t != nil {
			g.title = oneLine(html.UnescapeString(t[1]), 80)
		}
	} else {
		src = mdSkip.ReplaceAllString(src, "")
		if h := mdHead.FindStringSubmatchIndex(src); h != nil {
			g.title = oneLine(mdMark.ReplaceAllString(src[h[2]:h[3]], "$1"), 80)
			src = src[h[1]:]
		}
		g.text = oneLine(html.UnescapeString(mdMark.ReplaceAllString(mdHead.ReplaceAllString(src, ""), "$1")), 160)
	}
	peeks.Store(key, g)
	m.Title, m.Text = g.title, g.text
}
