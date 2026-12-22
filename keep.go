package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// 手元のHTMLが localStorage に書いたものを、PCに残す。隔離したページはブラウザに何も残せず、閉じると消えてしまうため。
// 同じフォルダのページで分け合い、AIは mado data で読める。

const keepLimit = 4 << 20

type Kept struct {
	Dir  string            `json:"dir"`
	Set  map[string]string `json:"set"`
	Sent []Sent            `json:"sent,omitempty"` // mado.send() で送られた値。新しい順
}

type Sent struct {
	File  string          `json:"file"`
	At    int64           `json:"at"`
	Value json.RawMessage `json:"value"`
}

type Keeper struct {
	dir string
	mu  sync.Mutex
}

func (k *Keeper) file(dir string) string {
	sum := sha256.Sum256([]byte(dir))
	return filepath.Join(k.dir, hex.EncodeToString(sum[:12])+".json")
}

func (k *Keeper) read(dir string) (*Kept, error) {
	v := &Kept{Dir: dir, Set: map[string]string{}}
	b, err := os.ReadFile(k.file(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return v, nil
	}
	if err != nil {
		return nil, err
	}
	return v, json.Unmarshal(b, v)
}

func (k *Keeper) change(dir string, f func(*Kept)) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, err := k.read(dir)
	if err != nil {
		return err
	}
	f(v)
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(b) > keepLimit {
		return errors.New("このページが残せる量(4MB)を超えました")
	}
	if err := os.MkdirAll(k.dir, 0o700); err != nil {
		return err
	}
	tmp := k.file(dir) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, k.file(dir))
}

// handleKeep は、隔離したページからの書き込みを受ける。URLの署名が、そのページのものであることを示す。
func (s *Server) handleKeep(w http.ResponseWriter, r *http.Request, site *Site) {
	var in struct {
		Set  map[string]*string // 変わったものだけ。null は消したこと
		Wipe bool
		Send json.RawMessage
	}
	if !readBody(w, r, keepLimit, &in) {
		return
	}
	now := time.Now().UnixMilli()
	err := s.keep.change(site.home(), func(v *Kept) {
		if in.Wipe {
			clear(v.Set)
		}
		for key, val := range in.Set {
			if val == nil {
				delete(v.Set, key)
			} else {
				v.Set[key] = *val
			}
		}
		if in.Send != nil {
			v.Sent = slices.Insert(v.Sent, 0, Sent{site.file, now, in.Send})
			v.Sent = v.Sent[:min(len(v.Sent), 20)]
		}
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInsufficientStorage)
		return
	}
	out := map[string]any{}
	if in.Send != nil { // このページで質問していたなら、その答えになる
		out["heard"] = s.desk.Sent(site.file, in.Send)
	}
	sendJSON(w, out)
}

// Sent は、ページから送られた値を、そのページを見せている質問の答えにする。
func (d *Desk) Sent(file string, v json.RawMessage) bool {
	d.mu.Lock()
	has := func(c *Card) bool {
		return slices.ContainsFunc(c.Items, func(it Item) bool { return it.Path == file })
	}
	i := slices.IndexFunc(d.Cards, func(c *Card) bool { return c.Ask && has(c) })
	if i < 0 {
		i = slices.IndexFunc(d.Cards, has)
	}
	if i < 0 { // 質問されていないページ。そのファイルを作った仕事に、次に話しかけたときに渡す
		id := make([]byte, 3)
		rand.Read(id)
		c := &Card{ID: hex.EncodeToString(id), Ask: true, Dir: filepath.Dir(file), Text: filepath.Base(file), Items: []Item{{Name: filepath.Base(file), Path: file, Kind: KHTML}}, At: time.Now().UnixMilli()}
		if k := slices.IndexFunc(d.Jobs, func(j *Job) bool { return slices.Contains(j.Files, file) }); k >= 0 {
			c.Job, c.Agent = d.Jobs[k].ID, d.Jobs[k].Agent
		}
		d.Cards = slices.Insert(d.Cards, 0, c)
		d.Cards, i = d.Cards[:min(len(d.Cards), keepCards)], 0
	}
	id := d.Cards[i].ID
	d.mu.Unlock()
	heard, _ := d.Reply(id, Answer{Sent: v})
	return heard
}

// home は、保存を分け合う範囲。部品の読み込み先として一番上が決まるサイトではサイト全体、それ以外は同じフォルダにする。
func (t *Site) home() string {
	if t.whole {
		return t.root
	}
	return filepath.Dir(t.file)
}

// dataOf は、mado data が書き出す形。値がJSONなら、開いて読みやすくする。
func dataOf(k *Keeper, path string) (any, error) {
	n, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	dir := path
	if !n.IsDir() {
		dir = filepath.Dir(path)
	}
	for d := dir; ; d = filepath.Dir(d) { // サイト全体で分け合うときは、上のフォルダに残っている
		v, err := k.read(d)
		if err != nil {
			return nil, err
		}
		if len(v.Set) > 0 || len(v.Sent) > 0 {
			open := map[string]any{}
			for _, key := range slices.Sorted(maps.Keys(v.Set)) {
				var x any
				if json.Unmarshal([]byte(v.Set[key]), &x) != nil {
					x = v.Set[key]
				}
				open[key] = x
			}
			return map[string]any{"dir": d, "localStorage": open, "sent": v.Sent}, nil
		}
		if d == "/" || d == "." {
			return nil, errors.New("このページが残したものは、まだありません")
		}
	}
}
