package main

import (
	"cmp"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

type Entry struct {
	dir   int32 // Snapshot.dirs の番号
	isDir bool
	mtime int64 // ミリ秒
	size  int64
	name  string
	lower string
}

// Snapshot は1回の走査の結果。作ったあとは書き換えないので、ロックなしで読める。
type Snapshot struct {
	dirs    []string
	lowDirs []string
	entries []Entry
	within  []string         // dirs と同じ並びで、そのフォルダが入っているプロジェクト。置き場そのものなら空
	fresh   map[string]int64 // プロジェクトの中で最後にファイルが変わった時刻
	started time.Time
	took    time.Duration
}

func (s *Snapshot) path(e *Entry) string { return s.dirs[e.dir] + "/" + e.name }

type Index struct {
	fence *Fence
	roots []string
	skip  map[string]bool
	homes []string // プロジェクトの置き場。この直下の1つずつを、ひとまとまりとして扱う。長い順

	mu   sync.Mutex
	cond *sync.Cond
	snap *Snapshot
	busy bool
}

func newIndex(f *Fence, roots, skip []string, projects string) *Index {
	ix := &Index{fence: f, roots: roots, skip: map[string]bool{}, snap: &Snapshot{}}
	ix.homes = slices.Concat(f.hidden, f.roots, roots)
	if projects != "" {
		ix.homes = append(ix.homes, projects)
	}
	slices.SortFunc(ix.homes, func(a, b string) int { return len(b) - len(a) })
	ix.cond = sync.NewCond(&ix.mu)
	for _, s := range skip {
		ix.skip[s] = true
	}
	return ix
}

func (ix *Index) Current() *Snapshot {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	return ix.snap
}

// Since は t 以降に始めた走査の結果を返す。常駐監視はせず、見られたときだけ走査する。
func (ix *Index) Since(t time.Time) *Snapshot {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	for ix.snap.started.Before(t) {
		if ix.busy {
			ix.cond.Wait()
			continue
		}
		ix.busy = true
		ix.mu.Unlock()
		s := ix.scan()
		ix.mu.Lock()
		ix.snap, ix.busy = s, false
		ix.cond.Broadcast()
		go debug.FreeOSMemory() // 走査で膨らんだ分を、見ていない間まで抱えない
	}
	return ix.snap
}

func (ix *Index) scan() *Snapshot {
	s := &Snapshot{started: time.Now()}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())

	var walk func(dir string)
	walk = func(dir string) {
		defer wg.Done()
		sem <- struct{}{}
		found, subs := ix.readDir(dir)
		<-sem
		mu.Lock()
		id := int32(len(s.dirs))
		s.dirs = append(s.dirs, dir)
		s.lowDirs = append(s.lowDirs, strings.ToLower(dir))
		for i := range found {
			found[i].dir = id
		}
		s.entries = append(s.entries, found...)
		mu.Unlock()
		for _, sub := range subs {
			wg.Add(1)
			go walk(sub)
		}
	}
	for _, r := range ix.roots {
		if st, err := os.Stat(r); err == nil && st.IsDir() {
			wg.Add(1)
			go walk(filepath.Clean(r))
		}
	}
	wg.Wait()
	s.entries = slices.Clip(s.entries)
	s.within, s.fresh = make([]string, len(s.dirs)), map[string]int64{}
	for i, d := range s.dirs {
		s.within[i] = ix.project(d)
	}
	for i := range s.entries {
		if e := &s.entries[i]; !e.isDir && !generated(e.name) {
			g := s.project(e)
			s.fresh[g] = max(s.fresh[g], e.mtime)
		}
	}
	s.took = time.Since(s.started)
	return s
}

// project は、フォルダが入っているプロジェクトを返す。置き場そのものなら空を返す。
func (ix *Index) project(dir string) string {
	for _, h := range ix.homes {
		if dir == h {
			return ""
		}
		if rest, ok := strings.CutPrefix(dir, h+"/"); ok {
			name, _, _ := strings.Cut(rest, "/")
			return h + "/" + name
		}
	}
	return ""
}

func (s *Snapshot) project(e *Entry) string {
	switch in := s.within[e.dir]; {
	case in != "":
		return in
	case e.isDir:
		return s.path(e)
	}
	return s.dirs[e.dir]
}

// readDir は1つのフォルダを読む。dir は検査済みなので、ここでは直下の名前だけを調べる。
func (ix *Index) readDir(dir string) (found []Entry, subs []string) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, nil // 走査中に消えたか、権限のないフォルダ
	}
	defer f.Close()
	list, _ := f.ReadDir(-1) // 途中で失敗しても、読めた分は使う
	for _, d := range list {
		// ビルド用の一時領域(Cargo や Gradle)と Python の仮想環境は、この目印を持つ。
		if n := d.Name(); n == "CACHEDIR.TAG" || n == "pyvenv.cfg" || n == "intermediates" {
			return nil, nil
		}
	}
	found = make([]Entry, 0, len(list))
	for _, d := range list {
		name := d.Name()
		if strings.HasPrefix(name, ".") || isSecretName(name) || (!d.IsDir() && !d.Type().IsRegular()) {
			continue
		}
		if d.IsDir() {
			full := dir + "/" + name
			if ix.skip[name] || ix.skip[full] || slices.Contains(ix.fence.blocks, full) {
				continue
			}
			subs = append(subs, full)
		}
		// フォルダの記述子から直接調べると、長いパスを毎回たどらずに済む。
		var st unix.Stat_t
		if unix.Fstatat(int(f.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW) != nil {
			continue
		}
		found = append(found, Entry{isDir: d.IsDir(), mtime: st.Mtim.Nano() / 1e6, size: st.Size, name: name, lower: strings.ToLower(name)})
	}
	return found, subs
}

// crowded は、件数が最も多いフォルダを返す。走査が遅いときに、除外する候補として記録する。
func (s *Snapshot) crowded(depth int) (string, int) {
	count := map[string]int{}
	top, most := "", 0
	for i := range s.entries {
		dir := s.dirs[s.entries[i].dir]
		at := 0
		for range depth {
			next := strings.IndexByte(dir[at+1:], '/')
			if next < 0 {
				at = len(dir)
				break
			}
			at += next + 1
		}
		key := dir[:at]
		count[key]++
		if count[key] > most {
			top, most = key, count[key]
		}
	}
	return top, most
}

// Hit は一覧の1行。JSONのキーは転送量を抑えるため短くする。
type Hit struct {
	Path string `json:"p"`
	Kind Kind   `json:"k"`
	Time int64  `json:"t"`
	Size int64  `json:"s"`
	More int    `json:"more,omitempty"` // 同じフォルダで省いた件数
}

func (s *Snapshot) hit(e *Entry) Hit {
	k := KDir
	if !e.isDir {
		k = kindOf(e.name)
	}
	return Hit{Path: s.path(e), Kind: k, Time: e.mtime, Size: e.size}
}

// Recent は新しい順。1つのフォルダが一覧を埋めないように、フォルダごとに perDir 件までにする。
func (s *Snapshot) Recent(want func(Kind) bool, limit, perDir int) []Hit {
	noise := s.noise(time.Now().AddDate(0, 0, -60).UnixMilli())
	var cand []*Entry
	for i := range s.entries {
		e := &s.entries[i]
		if noise(e) {
			continue
		}
		if !strings.Contains(e.name, ".") && e.size > 256<<10 {
			continue // 拡張子のない大きなファイルは、ほぼ実行ファイル
		}
		if k := kindOf(e.name); k == KOther || !want(k) {
			continue
		}
		cand = append(cand, e)
	}
	slices.SortFunc(cand, func(a, b *Entry) int { return int(max(-1, min(1, b.mtime-a.mtime))) })

	hits := []Hit{}
	shown := map[int32]int{}
	last := map[int32]int{}
	for _, e := range cand {
		if shown[e.dir] == perDir {
			hits[last[e.dir]].More++
			continue
		}
		if len(hits) == limit {
			continue
		}
		shown[e.dir]++
		last[e.dir] = len(hits)
		hits = append(hits, s.hit(e))
	}
	return hits
}

// Group は、検索で見つかったものをプロジェクトごとにまとめたもの。
type Group struct {
	Path  string `json:"p"`
	Total int    `json:"n"`
	Hits  []Hit  `json:"ls"`
}

const (
	maxGroups = 12
	maxHits   = 20 // 1つのまとまりから送る数
)

// score は、名前がどれだけ語に合うかを点にする。合わなければ0。名前での一致を、フォルダ名での一致より上に置く。
func (s *Snapshot) score(e *Entry, terms []string, now int64) int {
	score, inName := 0, false
	for _, t := range terms {
		at := strings.Index(e.lower, t)
		switch {
		case e.lower == t:
			score += 400
		case at == 0 && !e.isDir && strings.LastIndexByte(e.lower, '.') == len(t): // 拡張子を除いて同じ
			score += 380
		case at == 0:
			score += 200
		case at > 0:
			score += 120
		case strings.Contains(s.lowDirs[e.dir], t):
			score += 20
			continue
		default:
			return 0
		}
		inName = true
	}
	if !inName {
		return 0
	}
	switch root := e.isDir && s.within[e.dir] == ""; {
	case root: // プロジェクトそのもの
		score += 90
	case e.isDir: // 「main」のようなどこにでもあるフォルダで、ファイルを埋もれさせない
		score -= 20
		if slices.Contains(terms, e.lower) {
			score -= 100
		}
	case generated(e.name) || kindOf(e.name) == KOther:
		score -= 150
	default:
		score += recent(now-e.mtime, 90, 60, 25)
	}
	return max(1, score-min(60, len(s.dirs[e.dir])/4))
}

func recent(age int64, day, week, season int) int {
	switch {
	case age < 24*3600e3:
		return day
	case age < 7*24*3600e3:
		return week
	case age < 60*24*3600e3:
		return season
	}
	return 0
}

// Search は空白区切りの語をすべて含むものを、プロジェクトごとにまとめて返す。
// 最近変わったプロジェクトを上に置き、here を開いているときは、そのプロジェクトをさらに優先する。
func (s *Snapshot) Search(q, here string) []Group {
	terms := strings.Fields(strings.ToLower(q))
	if len(terms) == 0 {
		return []Group{}
	}
	type scored struct {
		e     *Entry
		score int
	}
	now := time.Now().UnixMilli()
	workers := runtime.NumCPU()
	parts := make([][]scored, workers)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for i := len(s.entries) * w / workers; i < len(s.entries)*(w+1)/workers; i++ {
				if n := s.score(&s.entries[i], terms, now); n > 0 {
					parts[w] = append(parts[w], scored{&s.entries[i], n})
				}
			}
		})
	}
	wg.Wait()
	all := slices.Concat(parts...)
	slices.SortFunc(all, func(a, b scored) int { return cmp.Or(b.score-a.score, cmp.Compare(b.e.mtime, a.e.mtime)) })

	groups, rank := []Group{}, map[string]int{}
	at := map[string]int{}
	for _, a := range all {
		p := s.project(a.e)
		i, ok := at[p]
		if !ok {
			i = len(groups)
			at[p] = i
			groups = append(groups, Group{Path: p, Hits: []Hit{}})
			rank[p] = a.score + recent(now-s.fresh[p], 200, 140, 60)
		}
		if groups[i].Total++; groups[i].Total <= maxHits {
			groups[i].Hits = append(groups[i].Hits, s.hit(a.e))
		}
	}
	mine := "" // 開いているファイルが入っているもの。置き場より、その中のプロジェクトを選ぶ
	for p := range rank {
		if len(p) > len(mine) && strings.HasPrefix(here+"/", p+"/") {
			mine = p
		}
	}
	rank[mine] += 250
	slices.SortStableFunc(groups, func(a, b Group) int {
		return cmp.Or(rank[b.Path]-rank[a.Path], cmp.Compare(s.fresh[b.Path], s.fresh[a.Path]))
	})
	return groups[:min(maxGroups, len(groups))]
}

// FindNote は Obsidian 形式の [[名前]] の行き先を探し、from に最も近いものを返す。
func (s *Snapshot) FindNote(target, from string) string {
	want := strings.ToLower(filepath.Base(target))
	best, bestShared := "", -1
	for i := range s.entries {
		e := &s.entries[i]
		if e.isDir || (e.lower != want && e.lower != want+".md") {
			continue
		}
		p := s.path(e)
		shared := 0
		for shared < min(len(p), len(from)) && p[shared] == from[shared] {
			shared++
		}
		if shared > bestShared {
			best, bestShared = p, shared
		}
	}
	return best
}
