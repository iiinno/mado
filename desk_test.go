package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func post(h http.Handler, target, body string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", target, strings.NewReader(body))
	r.Host = "pc:1"
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// 道具の呼び出しからスマホの答えまでを、本物のサーバーとMCPのやりとりで通す。
func TestMCP(t *testing.T) {
	t.Setenv("LC_ALL", "ja_JP.UTF-8")
	home, s, h := setup(t)
	write(t, home+"/data/key", "")
	srv := httptest.NewServer(h)
	defer srv.Close()
	pc := &PC{strings.TrimPrefix(srv.URL, "http://"), s.pcKey()}
	news := func() (v struct {
		News []News
		Busy bool
	}) {
		_ = json.Unmarshal(get(h, "/api/news").Body.Bytes(), &v)
		return v
	}
	if news().Busy {
		t.Error("AIを使っていないのに、つないだままにした")
	}
	connect := func(wait int) (say func(string), hear func(id int) string, done func()) {
		in, w := io.Pipe()
		r, out, err := os.Pipe() // 読まない返事があっても止まらないよう、溜められるものを使う
		if err != nil {
			t.Fatal(err)
		}
		m := &mcp{named: s.fence.named, pc: pc, talk: strconv.Itoa(wait), dir: home + "/p", wait: wait, keep: s.keep, out: out, calls: map[string]context.CancelFunc{},
			links: func(p []string) ([]string, error) { return p, nil }}
		ended := make(chan error)
		go func() { ended <- m.listen(in); out.Close() }()
		lines := bufio.NewScanner(r)
		return func(l string) { fmt.Fprintln(w, l) }, func(id int) string {
				for lines.Scan() {
					if strings.Contains(lines.Text(), fmt.Sprintf(`"id":%d,`, id)) {
						return lines.Text()
					}
				}
				t.Fatalf("%d への返事がない", id)
				return ""
			}, func() {
				w.Close()
				if err := <-ended; err != nil {
					t.Error(err)
				}
			}
	}
	question := func() Card {
		t.Helper()
		for range 200 {
			s.desk.mu.Lock()
			for _, c := range s.desk.Cards {
				if c.Ask && c.Answer == nil && s.desk.waits[c.ID] > 0 {
					s.desk.mu.Unlock()
					return *c
				}
			}
			s.desk.mu.Unlock()
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("質問が届かない")
		return Card{}
	}
	answer := func(id, rest string, heard bool) {
		t.Helper()
		if w := post(h, "/api/answer", `{"id":"`+id+`",`+rest+`}`); !strings.Contains(w.Body.String(), fmt.Sprintf(`"heard":%v`, heard)) {
			t.Errorf("AIに伝わったかの返事が違う: %s", w.Body)
		}
	}

	say, hear, done := connect(5)
	say(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"someai"}}}`)
	if a := hear(1); !strings.Contains(a, `"protocolVersion":"2025-03-26"`) || !strings.Contains(a, "mado_show で知らせる") {
		t.Errorf("始めの返事が違う: %s", a)
	}
	say(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	say(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if a := hear(2); strings.Count(a, `"inputSchema":{`) != 4 {
		t.Errorf("道具の一覧が違う: %s", a)
	}
	say(`壊れた行`)
	say(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"mado_ask","arguments":{"question":"どれ?","options":[{"label":"青","path":"page.html"},{"label":"赤","path":"` + home + `/p/note.md"}]}}}`)
	c := question()
	if c.Agent != "someai" || c.Items[0].Path != home+"/p/page.html" || !news().Busy {
		t.Errorf("質問が違う: %+v", c)
	}
	say(`{"jsonrpc":"2.0","id":4,"method":"ping"}`) // 待っている間も、ほかの用は受ける
	hear(4)
	if n := news().News; len(n) != 1 || n[0].Kind != "ask" || n[0].Pick != nil || !strings.HasPrefix(n[0].Pic, "/thumb?p=") {
		t.Errorf("知らせが違う: %+v", n)
	}
	answer(c.ID, `"pick":["青"],"text":" 余白を広く "`, true)
	if a := hear(3); !strings.Contains(a, `選んだもの: 青\nことば: 余白を広く`) || !strings.Contains(a, `"isError":false`) {
		t.Errorf("答えが違う: %s", a)
	}
	if n := news().News; len(n) != 1 || n[0].Kind != "gone" {
		t.Errorf("答えた後も知らせが残った: %+v", n)
	}
	say(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"mado_show","arguments":{"message":"鍵","paths":["` + home + `/.ssh/id_ed25519"]}}}`)
	if a := hear(5); !strings.Contains(a, `"isError":true`) {
		t.Errorf("見せてはいけないファイルを出せた: %s", a)
	}
	say(`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"mado_ask","arguments":{"question":"やめる質問"}}}`)
	c = question()
	say(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":6}}`)
	for range 200 {
		if s.desk.mu.Lock(); s.desk.waits[c.ID] == 0 {
			s.desk.mu.Unlock()
			break
		}
		s.desk.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	answer(c.ID, `"text":"遅れた答え"`, false)
	done()

	// 待つのをやめた後の答えは、会話を開き直しても、次に道具を使ったときに一度だけ届く
	say, hear, done = connect(1)
	defer done()
	call := func(id int, name, args string) string {
		say(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"%s","arguments":%s}}`, id, name, args))
		return hear(id)
	}
	if a := call(1, "mado_link", `{"paths":["/x"]}`); !strings.Contains(a, "遅れた答え") {
		t.Errorf("後からの答えが届かない: %s", a)
	}
	if a := call(2, "mado_read", `{}`); strings.Contains(a, "遅れた答え") {
		t.Errorf("同じ答えを二度伝えた: %s", a)
	}
	if a := call(3, "mado_ask", `{"question":"進めますか","options":[{"label":"はい"},{"label":"いいえ"}]}`); !strings.Contains(a, "まだ答えがない") {
		t.Errorf("時間切れの返事が違う: %s", a)
	}
	s.desk.mu.Lock()
	id := s.desk.Cards[0].ID
	s.desk.mu.Unlock()
	if n := news().News; !slices.Equal(n[len(n)-1].Pick, []string{"はい", "いいえ"}) {
		t.Errorf("知らせの上で答えられない: %+v", n)
	}
	answer(id, `"pick":["はい"]`, false)
	if a := call(4, "mado_read", `{"id":"`+id+`"}`); !strings.Contains(a, "選んだもの: はい") {
		t.Errorf("番号で読めない: %s", a)
	}
	s.desk.save()
	if d := newDesk(s.fence, s.names, s.desk.file); len(d.Cards) != 3 || d.N != s.desk.N || !d.known() {
		t.Error("動かし直すと、記録が消える")
	}
}

func TestWritesAreNarrow(t *testing.T) {
	_, s, inner := setup(t)
	a := &Access{hosts: []string{"pc:1"}, devices: []string{"phone"}, cache: map[string]cached{}}
	h := a.Wrap(inner)
	for name, c := range map[string]struct {
		path   string
		header []string
		want   int
	}{
		"画面からの答え":         {"/api/answer", []string{"X-Mado", "1", "Sec-Fetch-Site", "same-origin"}, 404},
		"アプリからの答え":        {"/api/answer", []string{"X-Mado", "1"}, 404},
		"印のない答え":          {"/api/answer", []string{"Sec-Fetch-Site", "same-origin"}, 405},
		"開発サーバーの画面からの命令":  {"/api/run", []string{"X-Mado", "1", "Sec-Fetch-Site", "same-site"}, 403},
		"ほかのサイトからの命令":     {"/api/run", []string{"X-Mado", "1", "Sec-Fetch-Site", "cross-site"}, 403},
		"合言葉のないコマンド":      {"/pc/card", nil, 403},
		"スマホからPCの口":       {"/pc/card", []string{pcHeader, s.pcKey(), "X-Forwarded-For", "100.0.0.1"}, 403},
		"ほかの口への書き込み":      {"/api/home", []string{"X-Mado", "1"}, 405},
		"署名のないページからの書き込み": {"/view/x.y/a.html", nil, 403},
	} {
		if name == "スマホからPCの口" {
			a.cache["100.0.0.1"] = cached{ok: true, at: time.Now()}
		}
		if w := post(h, c.path, `{"id":"なし"}`, c.header...); w.Code != c.want {
			t.Errorf("%s: %d、期待は %d (%s)", name, w.Code, c.want, strings.TrimSpace(w.Body.String()))
		}
	}
}

func TestKeep(t *testing.T) {
	t.Setenv("LC_ALL", "ja_JP.UTF-8")
	home, s, h := setup(t)
	write(t, home+"/p/form/a.html", "<p>a</p>")
	write(t, home+"/p/form/b.html", "<p>b</p>")
	at := s.token(home+"/p/form/a.html") + escape(slash(home)+"/p/form/a.html")
	if w := post(h, at, `{"set":{"n":"{\"x\":1}","名":"<&>\""}}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	post(h, at, `{"set":{"n":null,"m":"文"}}`)
	next := get(h, s.token(home+"/p/form/b.html")+escape(slash(home)+"/p/form/b.html")).Body.String()
	if !strings.Contains(next, "&#34;m&#34;:&#34;文&#34;") || strings.Contains(next, "&#34;n&#34;") {
		t.Errorf("同じフォルダのページに、残したものが届かない: %s", next[:200])
	}
	if shot := get(h, at+"?mado=shot").Body.String(); strings.Contains(shot, "文") || !strings.Contains(shot, "data-quiet") {
		t.Error("撮影のときに、残したものを読んだ")
	}
	if w := post(h, s.token(home+"/p/page.html")+escape(slash(home)+"/p/app.js"), `{}`); w.Code != 405 {
		t.Errorf("HTMLでないファイルへ書けた: %d", w.Code)
	}
	b, _ := json.Marshal(Card{Ask: true, Dir: home + "/p", Text: "書いて", Items: []Item{{Path: home + "/p/form/a.html"}}})
	post(h, "/pc/card", string(b), pcHeader, s.pcKey())
	post(h, at, `{"send":{"色":"赤"}}`)
	if a := s.desk.Cards[0].Answer; a == nil || a.String() != `ページから: {"色":"赤"}` {
		t.Errorf("ページからの答えが違う: %v", a)
	}
	v, err := dataOf(s.keep, home+"/p/form/a.html")
	if b, _ := json.Marshal(v); err != nil || !strings.Contains(string(b), `"m":"文"`) || !strings.Contains(string(b), `{"色":"赤"}`) {
		t.Errorf("ページに残したものの読み出しが違う: %s %v", b, err)
	}
}

// 設定の書き換えは、触らない所を変えず、外せば元に戻る。
func TestAgentSettings(t *testing.T) {
	json1 := "{\n  \"model\": \"x\",\n  \"mcpServers\": {\n    \"other\": {\n      \"command\": \"a && b > c\"\n    }\n  },\n  \"env\": {\n    \"B\": \"1\",\n    \"A\": \"2\"\n  }\n}\n"
	toml := "model = \"x\"\n\n[mcp_servers.other]\ncommand = \"a\"\n"
	for _, tool := range agentTools {
		src := json1
		if tool.path == nil {
			src = toml
		}
		on, err := tool.edit([]byte(src), "/x y/mado", true)
		if err != nil {
			t.Fatal(err)
		}
		again, _ := tool.edit(on, "/x y/mado", true)
		off, _ := tool.edit(again, "/x y/mado", false)
		if !bytes.Equal(on, again) || !tool.has(on) || tool.has(off) || !strings.Contains(string(on), "other") || !strings.Contains(string(on), `"/x y/mado"`) {
			t.Errorf("%s: 2回目で形が変わった\n%s", tool.id, again)
		}
		if string(off) != src {
			t.Errorf("%s: 元に戻らない\n%s", tool.id, off)
		}
	}
	codex := agentTools[1]
	mid := "[mcp_servers.mado]\ncommand = \"old\"\n\n[mcp_servers.mado.env]\nA = \"1\"\n\n[tui]\nx = 1\n"
	if off, _ := codex.edit([]byte(mid), "", false); string(off) != "[tui]\nx = 1\n" {
		t.Errorf("後ろの設定まで変えた: %q", off)
	}

	home := tempDir(t)
	write(t, home+"/.gemini/settings.json", json1)
	write(t, home+"/.grok/config.toml", toml)
	write(t, home+"/.pi/agent/x", "")
	var out bytes.Buffer
	for _, mode := range []string{"on", "on", "off"} {
		if err := agents(home, "/b/mado", mode, &out); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := os.ReadFile(home + "/.gemini/settings.json")
	b, _ := os.ReadFile(home + "/.grok/config.toml")
	kept, _ := filepath.Glob(home + "/.gemini/settings.json.mado-*")
	_, no := os.Stat(home + "/.codex")
	if string(a) != json1 || string(b) != toml || len(kept) != 1 || no == nil {
		t.Errorf("元に戻らないか、控えがない: %s", out.String())
	}
	if err := agents(home, "/b/mado", "おん", &out); err == nil {
		t.Error("知らない指定を受け付けた")
	}
}
