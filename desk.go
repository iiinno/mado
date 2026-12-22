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

// AIとスマホの間に立つ机。AIからの質問とできたものを並べ、スマホの答えを返す。
//
//	AI → PC     mado mcp(どのAIも、同じ道具を呼ぶ)が /pc/ に送る
//	スマホ      /api/desk で並んでいるものを読み、/api/answer で答え、/api/news で知らせを受け取る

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
	Talk   string  `json:"talk,omitempty"` // どの会話から来たか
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
	Kind  string   `json:"kind"` // ask・show・gone(前の知らせを消す)
	ID    string   `json:"id"`   // Card
	Title string   `json:"title,omitempty"`
	Text  string   `json:"text,omitempty"`
	URL   string   `json:"url,omitempty"`
	Pic   string   `json:"pic,omitempty"`
	Pick  []string `json:"pick,omitempty"` // 知らせの上で、そのまま答えられる選択肢
	At    int64    `json:"at"`
}

const (
	keepCards, keepNews = 40, 60
	usedFor             = 2 * time.Hour  // AIが最後にmadoとやりとりしてから、まだ使っているとみなす長さ
	askFor              = 12 * time.Hour // 質問に答えてもらうのを、つないだまま待つ長さ
)

type Desk struct {
	file  string
	fence *Fence
	names Names

	mu    sync.Mutex
	Cards []*Card       `json:"cards"` // 新しい順
	News  []News        `json:"news"`
	N     int64         `json:"n"`
	Used  int64         `json:"used"` // AIが最後にmadoとやりとりした時刻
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
	if !d.dirty { // 続けて変わるときは、1秒分をまとめて書く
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

func (d *Desk) where(dir string) string {
	if dir == "" || dir == d.names.home {
		return "ホーム"
	}
	if rest, ok := under(d.names.projects, dir); ok && rest != "" {
		dir, _, _ = strings.Cut(rest, "/")
	}
	return filepath.Base(dir)
}

// Use は、AIがmadoとつながったか、道具を使ったことを覚える。
func (d *Desk) Use() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.Used = time.Now().UnixMilli()
	d.changed()
}

// Left は、AIが待つのをやめた後に届いた答えを、一度だけ返す。会話を開き直すと番号が変わるので、同じフォルダの分も渡す。ホームで動くAIには、ほかの会話の分まで渡さない。
func (d *Desk) Left(talk, dir string, ja bool) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []string{}
	for _, c := range d.Cards {
		if c.Answer != nil && !c.Answer.Told && (c.Talk == talk || !within(d.names.home, dir) && within(c.Dir, dir)) {
			c.Answer.Told = true
			out = append(out, trf(ja, "「%s」への答え\n%s", c.Text, c.Answer.format(ja)))
		}
	}
	if len(out) > 0 {
		d.changed()
	}
	return out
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
func (d *Desk) Put(c *Card, ja bool) error {
	for i, it := range c.Items {
		if it.Path == "" {
			continue
		}
		n, err := d.fence.Resolve(it.Path)
		if err != nil {
			return fmt.Errorf("%s: %s", it.Path, errText(ja, err))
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
func (a *Answer) String() string { return a.format(cliJa()) }

func (a *Answer) format(ja bool) string {
	var l []string
	if len(a.Pick) > 0 {
		l = append(l, tr(ja, "選んだもの: ")+strings.Join(a.Pick, tr(ja, "、")))
	}
	if a.Text != "" {
		l = append(l, tr(ja, "ことば: ")+a.Text)
	}
	if len(a.Sent) > 0 {
		l = append(l, tr(ja, "ページから: ")+string(a.Sent))
	}
	return strings.Join(l, "\n")
}

// view は、画面に出す分。
func (d *Desk) view() map[string]any {
	now := time.Now().UnixMilli()
	cards := []Card{}
	for _, c := range d.Cards {
		if now-c.At < (7 * 24 * time.Hour).Milliseconds() {
			cards = append(cards, *c)
		}
	}
	return map[string]any{"cards": cards, "agents": d.known(), "now": now}
}

// busy は、知らせがこれから生まれそうかを返す。スマホは、これが false になれば、つなぎっぱなしをやめる。
func (d *Desk) busy() bool {
	now := time.Now().UnixMilli()
	return now-d.Used < usedFor.Milliseconds() ||
		slices.ContainsFunc(d.Cards, func(c *Card) bool { return c.Ask && c.Answer == nil && now-c.At < askFor.Milliseconds() })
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
			select { // 続けて変わるときは、まとめて送る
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

// known は、これまでにAIがつながったことがあるか。mu を持って呼ぶ。
func (d *Desk) known() bool { return d.Used > 0 || len(d.Cards) > 0 }

func (s *Server) handleNews(w http.ResponseWriter, r *http.Request) {
	ja := reqJa(r)
	w.Header().Set("Vary", "Accept-Language")
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	d := s.desk
	if since > d.count() { // PC側の記録が作り直された
		since = 0
	}
	make := func() any {
		out := []News{}
		for _, n := range d.News {
			if n.N > since {
				if !ja && n.Text == "ホーム" {
					if c := d.card(n.ID); c == nil || c.Dir == "" || c.Dir == d.names.home {
						n.Text = tr(ja, "ホーム")
					}
				}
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
		log.Print("read body: ", err)
		http.Error(w, tr(reqJa(r), "届いた内容を読めませんでした。もう一度送ってください"), http.StatusBadRequest)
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
		http.Error(w, errText(reqJa(r), err), http.StatusNotFound)
		return
	}
	sendJSON(w, map[string]any{"heard": heard})
}

// ---- PCの中のAIとのやりとり ----

const pcHeader = "X-Mado-Key"

// pcKey は、同じ利用者の mado コマンドだけが知る合言葉。data/key を読めることを確かめる。
func (s *Server) pcKey() string { return s.sign("mado command") }

func (s *Server) handlePC(w http.ResponseWriter, r *http.Request) {
	ja := reqJa(r)
	if r.Header.Get("X-Forwarded-For") != "" || !hmac.Equal([]byte(r.Header.Get(pcHeader)), []byte(s.pcKey())) {
		http.Error(w, tr(ja, "PCの中の mado コマンドだけが使えます"), http.StatusForbidden)
		return
	}
	switch strings.TrimPrefix(r.URL.Path, "/pc/") {
	case "hello":
		s.desk.Use()
		sendJSON(w, nil)
	case "left":
		q := r.URL.Query()
		sendJSON(w, s.desk.Left(q.Get("talk"), q.Get("dir"), ja))
	case "card":
		var c Card
		if !readBody(w, r, 256<<10, &c) {
			return
		}
		if err := s.desk.Put(&c, ja); err != nil {
			http.Error(w, errText(ja, err), http.StatusBadRequest)
			return
		}
		sendJSON(w, c)
	case "wait":
		sec, _ := strconv.Atoi(r.URL.Query().Get("t"))
		a, err := s.desk.Wait(r, r.URL.Query().Get("id"), time.Duration(sec)*time.Second)
		if err != nil {
			http.Error(w, errText(ja, err), http.StatusNotFound)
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
