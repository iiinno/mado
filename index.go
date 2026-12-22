package main

import (
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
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
	started time.Time
	took    time.Duration
}

func (s *Snapshot) path(e *Entry) string { return s.dirs[e.dir] + "/" + e.name }

type Index struct {
	fence *Fence
	roots []string
	skip  map[string]bool

	mu   sync.Mutex
	cond *sync.Cond
	snap *Snapshot
	busy bool
}

func newIndex(f *Fence, roots, skip []string) *Index {
	ix := &Index{fence: f, roots: roots, skip: map[string]bool{}, snap: &Snapshot{}}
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
	s.took = time.Since(s.started)
	return s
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
	cutoff := time.Now().AddDate(0, 0, -60).UnixMilli()
	var cand []*Entry
	for i := range s.entries {
		e := &s.entries[i]
		if e.isDir || e.mtime < cutoff || generated(e.name) {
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

// Search は空白区切りの語をすべて含むものを返す。名前での一致を、フォルダ名での一致より上に置く。
func (s *Snapshot) Search(q string, limit int) []Hit {
	terms := strings.Fields(strings.ToLower(q))
	if len(terms) == 0 {
		return []Hit{}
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
		wg.Add(1)
		go func() {
			defer wg.Done()
			lo, hi := len(s.entries)*w/workers, len(s.entries)*(w+1)/workers
		next:
			for i := lo; i < hi; i++ {
				e := &s.entries[i]
				score, inName := 0, 0
				for _, t := range terms {
					switch at := strings.Index(e.lower, t); {
					case e.lower == t:
						score += 400
						inName++
					case at == 0:
						score += 200
						inName++
					case at > 0:
						score += 120
						inName++
					case strings.Contains(s.lowDirs[e.dir], t):
						score += 20
					default:
						continue next
					}
				}
				if inName == 0 {
					continue
				}
				switch age := now - e.mtime; {
				case age < 24*3600e3:
					score += 90
				case age < 7*24*3600e3:
					score += 60
				case age < 60*24*3600e3:
					score += 25
				}
				if e.isDir {
					score += 40
				} else if generated(e.name) || kindOf(e.name) == KOther {
					score -= 60
				}
				score -= min(60, len(s.dirs[e.dir])/4)
				parts[w] = append(parts[w], scored{e, score})
			}
		}()
	}
	wg.Wait()
	all := slices.Concat(parts...)
	sort.Slice(all, func(i, j int) bool {
		if all[i].score != all[j].score {
			return all[i].score > all[j].score
		}
		return all[i].e.mtime > all[j].e.mtime
	})
	hits := make([]Hit, 0, limit)
	for _, a := range all[:min(limit, len(all))] {
		hits = append(hits, s.hit(a.e))
	}
	return hits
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
