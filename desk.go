package main

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// AIとスマホの間に立つ机。どのAIからも同じ形で、仕事の様子・できたもの・質問が届き、答えを返す。
//
//	AI → PC     mado hook(仕事の様子)、mado ask(質問)、mado show(できたもの)が /pc/ に送る
//	スマホ      /api/desk で今の様子を読み、/api/answer で答え、/api/news で知らせを受け取る
//
// AIごとの違いは hook.go が吸収するので、ここから先に AI の名前で分かれる処理はない。

type State string

const (
	Working State = "work"
	Waiting State = "wait" // 許可や答えを待っている
	Done    State = "done"
)

// Job は、AIへの頼みごと1回分。同じ会話で次を頼むと、同じ Job が始めからやり直す。
type Job struct {
	ID    string   `json:"id"`
	Agent string   `json:"agent"`
	Title string   `json:"title"`
	Dir   string   `json:"dir"`
	State State    `json:"state"`
	Doing string   `json:"doing,omitempty"`
	Say   string   `json:"say,omitempty"` // 終わったときの返事か、待っている理由
	Files []string `json:"files,omitempty"`
	Since int64    `json:"since"` // 頼んだ時刻
	At    int64    `json:"at"`    // 最後に動いた時刻
	Tools int      `json:"tools"`
}

type Item struct {
	Name string `json:"name"`
	Path string `json:"p,omitempty"`
	Kind Kind   `json:"k,omitempty"`
	Time int64  `json:"t,omitempty"`
}

// Card は、AIが人に見せるもの。Ask なら答えを待つ。
type Card struct {
	ID     string  `json:"id"`
	Ask    bool    `json:"ask"`
	Agent  string  `json:"agent,omitempty"`
	Job    string  `json:"job,omitempty"`
	Dir    string  `json:"dir"`
	Text   string  `json:"text"`
	Items  []Item  `json:"items,omitempty"`
	Many   bool    `json:"many,omitempty"`
	At     int64   `json:"at"`
	Answer *Answer `json:"answer,omitempty"`
}

type Answer struct {
	Pick []string        `json:"pick,omitempty"`
	Text string          `json:"text,omitempty"`
	Sent json.RawMessage `json:"sent,omitempty"` // ページが mado.send() で送った値
	At   int64           `json:"at"`
	Told bool            `json:"told"` // AIに伝わったか
}

// News は、スマホへの知らせ。番号が続いているので、つながっていなかった間の分も受け取れる。
type News struct {
	N     int64    `json:"n"`
	Kind  string   `json:"kind"` // ask・show・wait・done・gone(前の知らせを消す)
	ID    string   `json:"id"`   // Card か Job
	Title string   `json:"title,omitempty"`
	Text  string   `json:"text,omitempty"`
	URL   string   `json:"url,omitempty"`
	Pic   string   `json:"pic,omitempty"`
	Pick  []string `json:"pick,omitempty"` // 知らせの上で、そのまま答えられる選択肢
	Mins  int      `json:"mins,omitempty"`
	At    int64    `json:"at"`
}

const (
	keepJobs, keepCards, keepNews = 60, 40, 60
	lostAfter                     = time.Hour // これより長く動きがなければ、終わりの知らせが届かなかったとみなす
	askAfter                      = 20 * time.Second
)

type Desk struct {
	file  string
	fence *Fence
	names Names

	mu    sync.Mutex
	Jobs  []*Job        `json:"jobs"` // 新しい順
	Cards []*Card       `json:"cards"`
	News  []News        `json:"news"`
	N     int64         `json:"n"`
	wake  chan struct{} // 何か変わると閉じ、新しいものに替わる
	waits map[string]int
	dirty bool
}

func newDesk(fence *Fence, names Names, file string) *Desk {
	d := &Desk{file: file, fence: fence, names: names, wake: make(chan struct{}), waits: map[string]int{}}
	if b, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(b, d); err != nil {
			log.Printf("%s: %v", file, err)
		}
	}
	return d
}

// changed は、待っている相手を起こす。mu を持って呼ぶ。
func (d *Desk) changed() {
	close(d.wake)
	d.wake = make(chan struct{})
	if !d.dirty { // 道具を使うたびに書かず、1秒分をまとめる
		d.dirty = true
		time.AfterFunc(time.Second, d.save)
	}
}

func (d *Desk) save() {
	d.mu.Lock()
	b, err := json.Marshal(d)
	d.dirty = false
	d.mu.Unlock()
	if err == nil {
		tmp := d.file + ".tmp"
		if err = os.WriteFile(tmp, b, 0o600); err == nil {
			err = os.Rename(tmp, d.file)
		}
	}
	if err != nil {
		log.Print(err)
	}
}

func (d *Desk) job(id string) *Job {
	if i := slices.IndexFunc(d.Jobs, func(j *Job) bool { return j.ID == id }); i >= 0 {
		return d.Jobs[i]
	}
	return nil
}

func (d *Desk) card(id string) *Card {
	if i := slices.IndexFunc(d.Cards, func(c *Card) bool { return c.ID == id }); i >= 0 {
		return d.Cards[i]
	}
	return nil
}

func (d *Desk) tell(n News) {
	d.N++
	n.N, n.At = d.N, time.Now().UnixMilli()
	d.News = append(d.News, n)
	if len(d.News) > keepNews {
		d.News = slices.Delete(d.News, 0, len(d.News)-keepNews)
	}
}

// visible は、AIが触ったファイルのうち、スマホで開いてよいものだけを返す。
func (d *Desk) visible(dir string, files []string) (out []string) {
	for _, f := range files {
		if !filepath.IsAbs(f) {
			f = filepath.Join(dir, f)
		}
		if n, err := d.fence.Resolve(f); err == nil && !n.info.IsDir() {
			out = append(out, n.path)
		}
	}
	return out
}

func (d *Desk) where(dir string) string {
	if dir == "" || dir == d.names.home {
		return "ホーム"
	}
	if rest, ok := under(d.names.projects, dir); ok && rest != "" {
		dir, _, _ = strings.Cut(rest, "/")
	}
	return filepath.Base(dir)
}

// Hear は、AIの様子を1つ受け取る。返すのは、そのAIにまだ伝えていない答え。
func (d *Desk) Hear(e Event) (answers []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	j := d.job(e.Session)
	if j == nil {
		if e.What == Ended {
			return nil
		}
		j = &Job{ID: e.Session, Since: e.At, State: Working}
		d.Jobs = append(d.Jobs, j)
	}
	if e.At < j.At && e.What != Asked { // 裏で動くフックは、順番が入れ替わって届くことがある
		return nil
	}
	was := j.State
	j.At, j.Agent = e.At, e.Agent
	if e.Dir != "" {
		j.Dir = e.Dir
	}
	if t := oneLine(e.Title, 90); t != "" {
		j.Title = t
	}
	for _, f := range d.visible(e.Dir, e.Files) {
		j.Files = slices.Insert(slices.DeleteFunc(j.Files, func(x string) bool { return x == f }), 0, f)
	}
	j.Files = j.Files[:min(len(j.Files), 24)]
	if e.Child { // 手分けした先の動きは、触ったファイルだけを受け取る
		d.changed()
		return nil
	}
	switch e.What {
	case Asked:
		j.State, j.Since, j.Doing, j.Say, j.Files, j.Tools = Working, e.At, "", "", nil, 0
		for _, c := range d.Cards {
			if c.Answer != nil && !c.Answer.Told && (c.Job == j.ID || c.Job == "" && j.Dir != d.names.home && within(c.Dir, j.Dir)) {
				c.Answer.Told = true
				answers = append(answers, fmt.Sprintf("「%s」への、スマホからの答え。\n%s", c.Text, c.Answer))
			}
		}
	case Used:
		j.State, j.Tools, j.Say = Working, j.Tools+1, ""
		if e.Text != "" {
			j.Doing = oneLine(e.Text, 80)
		}
	case Blocked:
		j.State, j.Say = Waiting, oneLine(e.Text, 200)
		at := j.At
		time.AfterFunc(askAfter, func() { d.stillWaiting(j, at) }) // PCの前ですぐ答えたときは、知らせない
	case Finished, Ended:
		if j.State == Done {
			break
		}
		j.State, j.Doing, j.Say = Done, "", clip(strings.TrimSpace(e.Text), 600)
		if mins := int(j.At-j.Since) / 60000; mins >= 3 && e.What == Finished {
			n := News{Kind: "done", ID: j.ID, Title: cmpOr(j.Title, d.where(j.Dir)), Text: cmpOr(oneLine(j.Say, 240), d.where(j.Dir)), URL: "/ai/" + j.ID, Mins: mins}
			for _, f := range j.Files {
				if n.Pic = d.pic(f); n.Pic != "" {
					break
				}
			}
			d.tell(n)
		}
	}
	if was == Waiting && j.State != Waiting {
		d.withdraw(j.ID)
	}
	slices.SortStableFunc(d.Jobs, func(a, b *Job) int { return int(max(-1, min(1, b.At-a.At))) })
	d.Jobs = d.Jobs[:min(len(d.Jobs), keepJobs)]
	d.changed()
	return answers
}

func (d *Desk) stillWaiting(j *Job, at int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if j.State != Waiting || j.At != at {
		return
	}
	d.tell(News{Kind: "wait", ID: j.ID, Title: cmpOr(j.Title, d.where(j.Dir)), Text: cmpOr(j.Say, "許可を待っています"), URL: "/ai/" + j.ID})
	d.changed()
}

// withdraw は、用の済んだ知らせをスマホから消させる。
func (d *Desk) withdraw(id string) {
	if slices.ContainsFunc(d.News, func(n News) bool { return n.ID == id && n.Kind != "gone" }) {
		d.News = slices.DeleteFunc(d.News, func(n News) bool { return n.ID == id })
		d.tell(News{Kind: "gone", ID: id})
	}
}

func (d *Desk) pic(file string) string {
	n, err := d.fence.Resolve(file)
	if err != nil {
		return ""
	}
	if k := kindOf(n.path); k == KImage && extOf(n.path) != "svg" || k == KHTML || k == KVideo {
		return "/thumb?p=" + url.QueryEscape(n.path) + "&v=" + strconv.FormatInt(n.info.ModTime().UnixMilli(), 36)
	}
	return ""
}

// Put は、AIからの質問か、できたものを机に置く。
func (d *Desk) Put(c *Card) error {
	for i, it := range c.Items {
		if it.Path == "" {
			continue
		}
		n, err := d.fence.Resolve(it.Path)
		if err != nil {
			return fmt.Errorf("%s: %w", it.Path, err)
		}
		k := KDir
		if !n.info.IsDir() {
			k = kindOf(n.path)
		}
		c.Items[i] = Item{Name: cmpOr(it.Name, filepath.Base(n.path)), Path: n.path, Kind: k, Time: n.info.ModTime().UnixMilli()}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	id := make([]byte, 3)
	rand.Read(id)
	c.ID, c.At, c.Answer = hex.EncodeToString(id), time.Now().UnixMilli(), nil
	if c.Job == "" { // どの会話からかを知らせないAIは、同じフォルダで動いている仕事と結び付ける
		if i := slices.IndexFunc(d.Jobs, func(j *Job) bool { return j.State != Done && j.Dir == c.Dir }); i >= 0 {
			c.Job = d.Jobs[i].ID
		}
	}
	if j := d.job(c.Job); j != nil {
		c.Agent = cmpOr(c.Agent, j.Agent)
	}
	d.Cards = slices.Insert(d.Cards, 0, c)
	d.Cards = d.Cards[:min(len(d.Cards), keepCards)]
	n := News{Kind: "show", ID: c.ID, Title: c.Text, Text: d.where(c.Dir), URL: "/ai/" + c.ID}
	if c.Ask {
		n.Kind = "ask"
	} else if len(c.Items) == 1 {
		n.URL = d.names.URL(c.Items[0].Path, 0)
	}
	plain := len(c.Items) <= 3 && !c.Many // 見比べるファイルがなければ、知らせの上で答えられる
	for _, it := range c.Items {
		if it.Path != "" {
			plain = false
			if n.Pic == "" {
				n.Pic = d.pic(it.Path)
			}
		} else {
			n.Pick = append(n.Pick, it.Name)
		}
	}
	if !plain {
		n.Pick = nil
	}
	d.tell(n)
	d.changed()
	return nil
}

var errNoCard = errors.New("この質問は、もうありません")

// Reply は、スマホからの答えを受け取る。heard は、AIがいま待っていて、すぐに伝わるか。
func (d *Desk) Reply(id string, a Answer) (heard bool, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := d.card(id)
	if c == nil {
		return false, errNoCard
	}
	a.At, a.Told = time.Now().UnixMilli(), false
	c.Answer = &a
	d.withdraw(id)
	d.changed()
	return d.waits[id] > 0, nil
}

// Wait は、答えが届くまで待つ。
func (d *Desk) Wait(r *http.Request, id string, limit time.Duration) (*Answer, error) {
	var stop <-chan time.Time
	if limit > 0 {
		t := time.NewTimer(limit)
		defer t.Stop()
		stop = t.C
	}
	d.mu.Lock()
	d.waits[id]++
	defer func() { d.waits[id]--; d.mu.Unlock() }()
	for {
		c := d.card(id)
		if c == nil {
			return nil, errNoCard
		}
		if c.Answer != nil {
			c.Answer.Told = true
			d.changed()
			return c.Answer, nil
		}
		wake := d.wake
		d.mu.Unlock()
		done := false
		select {
		case <-wake:
		case <-stop:
			done = true
		case <-r.Context().Done():
			done = true
		}
		d.mu.Lock()
		if done {
			return nil, nil
		}
	}
}

// String は、AIが読む形。
func (a *Answer) String() string {
	var l []string
	if len(a.Pick) > 0 {
		l = append(l, "選んだもの: "+strings.Join(a.Pick, "、"))
	}
	if a.Text != "" {
		l = append(l, "ことば: "+a.Text)
	}
	if len(a.Sent) > 0 {
		l = append(l, "ページから: "+string(a.Sent))
	}
	return strings.Join(l, "\n")
}

// view は、画面に出す分。すぐ終わる自動の処理は、並べても見る意味がないので外す。
func (d *Desk) view() map[string]any {
	now := time.Now().UnixMilli()
	jobs, cards := []Job{}, []Card{}
	for _, j := range d.Jobs {
		age := now - j.At
		switch {
		case j.State == Done && (age > (24*time.Hour).Milliseconds() || j.At-j.Since < 60_000 && len(j.Files) == 0),
			j.State != Done && age > lostAfter.Milliseconds(),
			j.State == Working && j.Tools == 0 && now-j.Since < 15_000:
			continue
		}
		jobs = append(jobs, *j)
	}
	for _, c := range d.Cards {
		if now-c.At < (7 * 24 * time.Hour).Milliseconds() {
			cards = append(cards, *c)
		}
	}
	return map[string]any{"jobs": jobs, "cards": cards, "now": now}
}

// busy は、知らせがこれから生まれそうかを返す。スマホは、これが false になれば、つなぎっぱなしをやめる。
func (d *Desk) busy() bool {
	now := time.Now().UnixMilli()
	return slices.ContainsFunc(d.Jobs, func(j *Job) bool { return j.State != Done && now-j.At < lostAfter.Milliseconds() }) ||
		slices.ContainsFunc(d.Cards, func(c *Card) bool { return c.Ask && c.Answer == nil && now-c.At < (12*time.Hour).Milliseconds() })
}

// ---- スマホとのやりとり ----

// stream は、make が返す中身が変わるたびに送る。ask が同じ中身を返す間は、何も送らない。
func (d *Desk) stream(w http.ResponseWriter, r *http.Request, gap time.Duration, make func() any) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	rc := http.NewResponseController(w)
	last := ""
	ping := time.NewTicker(4 * time.Minute) // 切れたことに気づくためだけの合図。スマホを起こす回数を減らすため、間を長く取る
	defer ping.Stop()
	for {
		d.mu.Lock()
		b, _ := json.Marshal(make())
		wake := d.wake
		d.mu.Unlock()
		if now := string(b); now != last {
			last = now
			if _, err := fmt.Fprintf(w, "data: %s\n\n", now); err != nil || rc.Flush() != nil {
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-wake:
			select { // 道具を続けて使っている間は、まとめて送る
			case <-time.After(gap):
			case <-r.Context().Done():
				return
			}
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		}
	}
}

func streaming(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "text/event-stream")
}

func (s *Server) handleDesk(w http.ResponseWriter, r *http.Request) {
	if streaming(r) {
		s.desk.stream(w, r, 1500*time.Millisecond, func() any { v := s.desk.view(); delete(v, "now"); return v })
		return
	}
	s.desk.mu.Lock()
	v := s.desk.view()
	s.desk.mu.Unlock()
	sendJSON(w, v)
}

// handleJob は、仕事が触ったファイルを、一覧に並べられる形で返す。
func (s *Server) handleJob(w http.ResponseWriter, r *http.Request) {
	s.desk.mu.Lock()
	var files []string
	if j := s.desk.job(r.URL.Query().Get("id")); j != nil {
		files = slices.Clone(j.Files)
	}
	s.desk.mu.Unlock()
	out := []Hit{}
	for _, f := range files {
		if n, err := s.fence.Resolve(f); err == nil {
			out = append(out, Hit{Path: n.path, Kind: kindOf(n.path), Time: n.info.ModTime().UnixMilli(), Size: n.info.Size()})
		}
	}
	sendJSON(w, map[string]any{"files": out})
}

// known は、これまでにAIの様子が届いたことがあるか。
func (d *Desk) known() bool { d.mu.Lock(); defer d.mu.Unlock(); return len(d.Jobs)+len(d.Cards) > 0 }

func (s *Server) handleNews(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	d := s.desk
	if since > d.count() { // PC側の記録が作り直された
		since = 0
	}
	make := func() any {
		out := []News{}
		for _, n := range d.News {
			if n.N > since {
				out = append(out, n)
			}
		}
		return map[string]any{"news": out, "n": d.N, "busy": d.busy()}
	}
	if streaming(r) {
		s.desk.stream(w, r, 300*time.Millisecond, make)
		return
	}
	d.mu.Lock()
	v := make()
	d.mu.Unlock()
	sendJSON(w, v)
}

func (d *Desk) count() int64 { d.mu.Lock(); defer d.mu.Unlock(); return d.N }

func readBody(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v); err != nil {
		http.Error(w, "送られた中身を読めません: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func (s *Server) handleAnswer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID   string
		Pick []string
		Text string
	}
	if !readBody(w, r, 64<<10, &in) {
		return
	}
	heard, err := s.desk.Reply(in.ID, Answer{Pick: in.Pick, Text: strings.TrimSpace(in.Text)})
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	sendJSON(w, map[string]any{"heard": heard})
}

// ---- PCの中のAIとのやりとり ----

const pcHeader = "X-Mado-Key"

// pcKey は、同じ利用者の mado コマンドだけが知る合言葉。data/key を読めることを確かめる。
func (s *Server) pcKey() string { return s.sign("mado command") }

func (s *Server) handlePC(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Forwarded-For") != "" || !hmac.Equal([]byte(r.Header.Get(pcHeader)), []byte(s.pcKey())) {
		http.Error(w, "PCの中の mado コマンドだけが使えます", http.StatusForbidden)
		return
	}
	switch strings.TrimPrefix(r.URL.Path, "/pc/") {
	case "hook":
		var e Event
		if readBody(w, r, 1<<20, &e) {
			sendJSON(w, s.desk.Hear(e))
		}
	case "card":
		var c Card
		if !readBody(w, r, 256<<10, &c) {
			return
		}
		if err := s.desk.Put(&c); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		sendJSON(w, c)
	case "wait":
		sec, _ := strconv.Atoi(r.URL.Query().Get("t"))
		a, err := s.desk.Wait(r, r.URL.Query().Get("id"), time.Duration(sec)*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		sendJSON(w, a)
	default:
		http.NotFound(w, r)
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func oneLine(s string, n int) string { return clip(strings.Join(strings.Fields(s), " "), n) }
