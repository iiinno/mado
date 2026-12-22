package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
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

// どのAIのフックも、同じ形の動きになる。
func TestHookShapes(t *testing.T) {
	for name, c := range map[string]struct {
		agent, event, in string
		want             Event
		no               bool
	}{
		"Claudeへの依頼": {agent: "claude", in: `{"hook_event_name":"UserPromptSubmit","session_id":"s","cwd":"/w","prompt":"<system-reminder>\n内緒\n</system-reminder>\n# 直して\n詳しく"}`,
			want: Event{Agent: "claude", Session: "s", What: Asked, Dir: "/w", Title: "直して"}},
		"Claudeの書き込み": {agent: "claude", in: `{"hook_event_name":"PostToolUse","session_id":"s","cwd":"/w","tool_name":"Edit","tool_input":{"file_path":"/w/a.md"}}`,
			want: Event{Agent: "claude", Session: "s", What: Used, Dir: "/w", Text: "a.md", Files: []string{"/w/a.md"}}},
		"読むだけの道具": {agent: "claude", in: `{"hook_event_name":"PostToolUse","session_id":"s","tool_name":"Read","tool_input":{"file_path":"/w/a.md"}}`,
			want: Event{Agent: "claude", Session: "s", What: Used}},
		"手分けした先": {agent: "claude", in: `{"hook_event_name":"PostToolUse","session_id":"s","agent_id":"x","tool_name":"Bash","tool_input":{"command":"ls","description":"一覧"}}`,
			want: Event{Agent: "claude", Session: "s", What: Used, Text: "一覧", Child: true}},
		"質問": {agent: "claude", in: `{"hook_event_name":"PreToolUse","session_id":"s","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"どちらにしますか"}]}}`,
			want: Event{Agent: "claude", Session: "s", What: Blocked, Text: "どちらにしますか"}},
		"許可": {agent: "codex", in: `{"hook_event_name":"PermissionRequest","session_id":"s","tool_name":"Bash","tool_input":{"command":"rm -rf x"}}`,
			want: Event{Agent: "codex", Session: "s", What: Blocked, Text: "許可を待っています: rm -rf x"}},
		"Codexの差分": {agent: "codex", in: `{"hook_event_name":"PostToolUse","session_id":"s","tool_name":"apply_patch","tool_input":{"command":"*** Begin Patch\n*** Add File: b.md\n+x\n*** Update File: c.go\n"}}`,
			want: Event{Agent: "codex", Session: "s", What: Used, Text: "b.md", Files: []string{"b.md", "c.go"}}},
		"Geminiの終わり": {agent: "gemini", in: `{"hook_event_name":"AfterAgent","session_id":"s","cwd":"/w","prompt_response":"できた"}`,
			want: Event{Agent: "gemini", Session: "s", What: Finished, Dir: "/w", Text: "できた"}},
		"Antigravityの依頼": {agent: "antigravity", event: "PreInvocation", in: `{"conversationId":"s","invocationNum":0,"workspacePaths":["/w"],"lastUserInput":"作って"}`,
			want: Event{Agent: "antigravity", Session: "s", What: Asked, Dir: "/w", Title: "作って"}},
		"Antigravityの考え直し": {agent: "antigravity", event: "PreInvocation", in: `{"conversationId":"s","invocationNum":3,"lastUserInput":"作って"}`,
			want: Event{Agent: "antigravity", Session: "s", What: Used}},
		"Antigravityの手分け": {agent: "antigravity", event: "PostToolUse", in: `{"conversationId":"k","rootConversationId":"s","toolCall":{"name":"write_file","args":{"Path":"/w/a.html"}}}`,
			want: Event{Agent: "antigravity", Session: "s", What: Used, Text: "a.html", Files: []string{"/w/a.html"}, Child: true}},
		"Antigravityの一休み": {agent: "antigravity", event: "Stop", in: `{"conversationId":"s","fullyIdle":false}`, no: true},
		"Grokは名乗らなくても分かる": {agent: "claude", in: `{"hookEventName":"pre_tool_use","sessionId":"s","workspaceRoot":"/w","toolName":"run_terminal_command","toolInput":{"command":"make"}}`,
			want: Event{Agent: "grok", Session: "s", What: Used, Dir: "/w", Text: "make"}},
		"関係のない動き": {agent: "claude", in: `{"hook_event_name":"PreCompact","session_id":"s"}`, no: true},
		"壊れた入力":   {agent: "claude", in: `{`, no: true},
	} {
		got, ok := readHook(c.agent, c.event, []byte(c.in))
		got.At = 0
		a, _ := json.Marshal(got)
		b, _ := json.Marshal(c.want)
		if ok == c.no || ok && !bytes.Equal(a, b) {
			t.Errorf("%s: %v %s\n期待は %s", name, ok, a, b)
		}
	}
}

func TestDesk(t *testing.T) {
	home, s, h := setup(t)
	write(t, home+"/data/key", "")
	key := []string{pcHeader, s.pcKey()}
	at := time.Now().Add(-20 * time.Minute).UnixMilli()
	hear := func(e Event) []string {
		t.Helper()
		e.Session, e.Agent, e.Dir = "s", "claude", home+"/p"
		if e.At == 0 {
			at += 1000
			e.At = at
		}
		b, _ := json.Marshal(e)
		w := post(h, "/pc/hook", string(b), key...)
		var out []string
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return out
	}
	desk := func() (v struct {
		Jobs  []Job
		Cards []Card
	}) {
		_ = json.Unmarshal(get(h, "/api/desk").Body.Bytes(), &v)
		return v
	}
	news := func() (v struct {
		News []News
		Busy bool
	}) {
		_ = json.Unmarshal(get(h, "/api/news").Body.Bytes(), &v)
		return v
	}
	hear(Event{What: Asked, Title: "直して"})
	hear(Event{What: Used, Files: []string{home + "/p/note.md", home + "/.ssh/id_ed25519", "page.html"}, Text: "page.html"})
	if j := desk().Jobs[0]; j.State != Working || j.Title != "直して" || !slices.Equal(j.Files, []string{home + "/p/page.html", home + "/p/note.md"}) {
		t.Errorf("仕事の様子が違う: %+v", j)
	}
	if !news().Busy {
		t.Error("動いているのに、手が空いている扱いになった")
	}
	late := at - 500
	hear(Event{What: Finished, Text: "できました", At: time.Now().UnixMilli()})
	hear(Event{What: Used, Text: "遅れて届いた", At: late})
	if j := desk().Jobs[0]; j.State != Done || j.Say != "できました" {
		t.Errorf("終わった仕事が違う: %+v", j)
	}
	if n := news(); n.Busy || len(n.News) != 1 || n.News[0].Kind != "done" || n.News[0].Mins < 15 || !strings.HasPrefix(n.News[0].Pic, "/thumb?p=") {
		t.Errorf("終わりの知らせが違う: %+v", n)
	}

	put := func(c Card) (out Card) {
		t.Helper()
		b, _ := json.Marshal(c)
		w := post(h, "/pc/card", string(b), key...)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return out
	}
	// 待っている間に答えると、その場で伝わる
	c := put(Card{Ask: true, Dir: home + "/p", Text: "どれ?", Items: []Item{{Path: home + "/p/page.html"}, {Path: home + "/p/note.md"}}})
	got := make(chan string)
	go func() { got <- get(h, "/pc/wait?t=5&id="+c.ID, key...).Body.String() }()
	for range 100 {
		if s.desk.mu.Lock(); s.desk.waits[c.ID] > 0 {
			s.desk.mu.Unlock()
			break
		}
		s.desk.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	if w := post(h, "/api/answer", `{"id":"`+c.ID+`","pick":["page.html"],"text":" 余白を広く "}`); !strings.Contains(w.Body.String(), `"heard":true`) {
		t.Errorf("待っているのに、伝わらない扱いになった: %s", w.Body)
	}
	if a := <-got; !strings.Contains(a, `"pick":["page.html"]`) || !strings.Contains(a, `"text":"余白を広く"`) {
		t.Errorf("答えが違う: %s", a)
	}
	if n := news().News; n[len(n)-1].Kind != "gone" || slices.ContainsFunc(n, func(n News) bool { return n.Kind == "ask" }) {
		t.Errorf("答えた後も知らせが残った: %+v", n)
	}
	// 待っていなければ、次に頼んだときに一度だけ伝わる
	c = put(Card{Ask: true, Dir: home + "/p", Text: "進めますか", Items: []Item{{Name: "はい"}, {Name: "いいえ"}}})
	if n := news().News; !slices.Equal(n[len(n)-1].Pick, []string{"はい", "いいえ"}) {
		t.Errorf("知らせの上で答えられない: %+v", n)
	}
	if w := post(h, "/api/answer", `{"id":"`+c.ID+`","pick":["はい"]}`); !strings.Contains(w.Body.String(), `"heard":false`) {
		t.Errorf("待っていないのに、伝わった扱いになった: %s", w.Body)
	}
	at = time.Now().UnixMilli()
	if a := hear(Event{What: Asked, Title: "続けて"}); len(a) != 1 || !strings.Contains(a[0], "選んだもの: はい") {
		t.Errorf("次に頼んだときに伝わらない: %q", a)
	}
	if a := hear(Event{What: Asked, Title: "もう一度"}); len(a) != 0 {
		t.Errorf("同じ答えを二度伝えた: %q", a)
	}
	// 見せてはいけないファイルは出せない
	b, _ := json.Marshal(Card{Dir: home, Text: "鍵", Items: []Item{{Path: home + "/.ssh/id_ed25519"}}})
	if w := post(h, "/pc/card", string(b), key...); w.Code != 400 {
		t.Errorf("見せてはいけないファイルを出せた: %d", w.Code)
	}
	s.desk.save()
	if d := newDesk(s.fence, s.names, s.desk.file); len(d.Cards) != 2 || len(d.Jobs) != 1 || d.N != s.desk.N {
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
		"合言葉のないコマンド":      {"/pc/hook", nil, 403},
		"スマホからPCの口":       {"/pc/hook", []string{pcHeader, s.pcKey(), "X-Forwarded-For", "100.0.0.1"}, 403},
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
	home, s, h := setup(t)
	write(t, home+"/p/form/a.html", "<p>a</p>")
	write(t, home+"/p/form/b.html", "<p>b</p>")
	at := s.token(home+"/p/form/a.html") + escape(home+"/p/form/a.html")
	if w := post(h, at, `{"set":{"n":"{\"x\":1}","名":"<&>\""}}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	post(h, at, `{"set":{"n":null,"m":"文"}}`)
	next := get(h, s.token(home+"/p/form/b.html")+escape(home+"/p/form/b.html")).Body.String()
	if !strings.Contains(next, "&#34;m&#34;:&#34;文&#34;") || strings.Contains(next, "&#34;n&#34;") {
		t.Errorf("同じフォルダのページに、残したものが届かない: %s", next[:200])
	}
	if shot := get(h, at+"?mado=shot").Body.String(); strings.Contains(shot, "文") || !strings.Contains(shot, "data-quiet") {
		t.Error("撮影のときに、残したものを読んだ")
	}
	if w := post(h, s.token(home+"/p/page.html")+escape(home+"/p/app.js"), `{}`); w.Code != 405 {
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
		t.Errorf("mado data が違う: %s %v", b, err)
	}
}

// 設定の書き換えは、触らない所の並びを変えず、外せば元に戻る。
func TestAgentSettings(t *testing.T) {
	src := "{\n  \"model\": \"x\",\n  \"hooks\": {\n    \"Stop\": [\n      {\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n            \"command\": \"a && b > c\"\n          }\n        ]\n      }\n    ]\n  },\n  \"env\": {\n    \"B\": \"1\",\n    \"A\": \"2\"\n  }\n}\n"
	for _, tool := range agentTools {
		if tool.body != "" {
			continue
		}
		on, err := tool.edit([]byte(src), "/x y/mado", true)
		if err != nil {
			t.Fatal(err)
		}
		again, _ := tool.edit(on, "/x y/mado", true)
		off, _ := tool.edit(again, "/x y/mado", false)
		if !bytes.Equal(on, again) || !ours(on) || !strings.Contains(string(on), "a && b > c") {
			t.Errorf("%s: 2回目で形が変わった\n%s", tool.id, again)
		}
		if string(off) != src {
			t.Errorf("%s: 元に戻らない\n%s", tool.id, off)
		}
	}
	home := t.TempDir()
	write(t, home+"/.claude/settings.json", src)
	write(t, home+"/.grok/x", "")
	write(t, home+"/.pi/agent/x", "")
	var out bytes.Buffer
	for _, mode := range []string{"on", "on", "off"} {
		if err := agents(home, "/b/mado", mode, &out); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(home + "/.claude/settings.json")
	_, e1 := os.Stat(home + "/.grok/hooks/mado.json")
	_, e2 := os.Stat(home + "/.pi/agent/extensions/mado.ts")
	_, e3 := os.Stat(home + "/.codex")
	if string(b) != src || e1 == nil || e2 == nil || e3 == nil {
		t.Errorf("外した後に残ったものがある: %s", out.String())
	}
	if err := agents(home, "/b/mado", "おん", &out); err == nil {
		t.Error("知らない指定を受け付けた")
	}
}

func TestMade(t *testing.T) {
	home, s, h := setup(t)
	write(t, home+"/p/app/report.md", "---\na: b\n---\n# **結果**の[報告](x.md)\n\n- 速くなった\n")
	write(t, home+"/p/app/build/reports/x.html", "<title>x</title>")
	write(t, home+"/p/app/main.go", "package main")
	write(t, home+"/p/logo/icon-512.png", "")
	write(t, home+"/p/art/icon-ideas.png", "")
	then := time.Now().Add(-time.Hour)
	for i := range bulk { // 作業ツリーを作ったときのように、一度に書かれたもの
		f := fmt.Sprintf("%s/p/app/tree/%d/copied.md", home, i)
		write(t, f, "# 前からある文書")
		os.Chtimes(f, then, then)
	}
	var v struct {
		Made []Made
		Code []Coded
	}
	if err := json.Unmarshal(get(h, "/api/home?fresh").Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(v.Made, func(m Made) bool { return m.Path == home+"/p/app/report.md" })
	if i < 0 || v.Made[i].Title != "結果の報告" || v.Made[i].Text != "速くなった" {
		t.Errorf("文書の題名と書き出しが違う: %+v", v.Made)
	}
	if slices.ContainsFunc(v.Made, func(m Made) bool { return strings.Contains(m.Path, "/build/") }) {
		t.Error("ビルドで出たものが並んだ")
	}
	has := func(name string) bool {
		return slices.ContainsFunc(v.Made, func(m Made) bool { return strings.HasSuffix(m.Path, name) })
	}
	if has("copied.md") {
		t.Error("写しただけのものが並んだ")
	}
	if has("icon-512.png") || !has("icon-ideas.png") {
		t.Errorf("外すのは、大きさ違いのアイコンだけ: %+v", v.Made)
	}
	if !slices.ContainsFunc(v.Code, func(c Coded) bool { return c.Path == home+"/p/app" && c.Count == 1 }) {
		t.Errorf("コードのまとまりが違う: %+v", v.Code)
	}
	_ = s
}

func TestScripts(t *testing.T) {
	home, s, h := setup(t)
	write(t, home+"/p/web/package.json", `{"scripts":{"build":"x","dev":"vite"}}`)
	write(t, home+"/p/pnpm-lock.yaml", "")
	if l := scriptsIn(home + "/p/web"); len(l) != 2 || l[0].Name != "dev" || manager(home+"/p/web") != "pnpm" {
		t.Errorf("命令の並びか道具が違う: %+v", l)
	}
	if w := post(h, "/api/run", `{"dir":"`+home+`/p/web","name":"rm -rf"}`); w.Code != 404 {
		t.Errorf("書かれていない命令を動かそうとした: %d", w.Code)
	}
	_ = s
}
