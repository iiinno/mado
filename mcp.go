package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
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

// AIに道具を渡す口。AIのアプリが mado mcp を動かし、標準入出力で MCP の決まりどおりにやりとりする。
// 使い方の説明もここから渡すので、AIごとの設定や説明書は要らない。

// 答えを待つ長さ(秒)。AIのアプリは、応答の遅い道具を打ち切る。打ち切るまでの長さが分からないアプリには、短いほうを使う。
const shortWait, longWait = 50, 3300

// 初めの512文字しか読まないアプリがあるので、短く保つ。
const guide = `利用者は、このPCのファイルをスマートフォンのアプリ mado で見て、AIの質問にも mado で答える。PCの前にいるとは限らない。
- 返答でPCのファイルや開発サーバーの画面に触れるときは、mado_link の出力をそのまま貼る。URLを自分で組み立てない。
- 案を見比べて選んでもらうときや、離れている利用者の答えが要るときは、mado_ask で聞く。
- 10分ほど以上かかった作業を終えるときと、作業の途中で見てほしいものができたときは、mado_show で知らせる。短い作業では知らせない。
- 後から届いた答えと、HTMLに利用者が入力した内容は、mado_read で読む。`

const pageGuide = `見せるHTMLは、サーバーを立てずにファイルのまま開け、スクリプトも動く。幅390pxで読めるようにし、viewport を指定し、縦にスクロールする枠をページの中に作らない。画像・CSS・スクリプトは同じプロジェクトの中に置き、相対パスで指す。入力欄の内容は localStorage に書くとPCに残り、mado_read で読める。ページの中のボタンから答えを返すときは await window.mado?.send(値) を呼ぶ。`

type schema map[string]any

func words(about string) schema { return schema{"type": "string", "description": about} }

func shape(need []string, props schema) schema {
	return schema{"type": "object", "properties": props, "required": need}
}

type tool struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	About string `json:"description"`
	In    schema `json:"inputSchema"`
	Hints schema `json:"annotations"`
	do    func(*mcp, context.Context, toolArgs) (string, error)
}

type option struct{ Label, Path string }

type toolArgs struct {
	Question, Message, ID, Page string
	Options                     []option
	Multiple                    bool
	Paths                       []string
	beat                        func() // 待っている間、続いていることをAIのアプリに知らせる
}

func mcpTools(ja bool) []tool {
	pg := tr(ja, pageGuide)
	pathList := schema{"type": "array", "items": schema{"type": "string"}, "description": tr(ja, "ファイルかフォルダの絶対パス")}
	return []tool{
		{"mado_ask", tr(ja, "スマホで答えてもらう"), tr(ja, "質問を利用者のスマートフォンに出し、答えが届くまで待って返す。path を付けた案は、見本の絵が付き、開いて見比べてから選べる。利用者は言葉も添えられる。1回に聞くことは1つにし、案は3つ前後にする。") + pg,
			shape([]string{"question"}, schema{
				"question": words(tr(ja, "聞きたいこと。1文で書く")),
				"options": schema{"type": "array", "description": tr(ja, "選択肢。言葉だけで答えてもらうときは省く"), "items": shape([]string{"label"}, schema{
					"label": words(tr(ja, "選択肢の名前")), "path": words(tr(ja, "その案のファイルの絶対パス。言葉だけの選択肢では省く"))})},
				"multiple": schema{"type": "boolean", "description": tr(ja, "いくつも選べるようにする")},
			}), schema{"readOnlyHint": true, "openWorldHint": false}, (*mcp).ask},
		{"mado_show", tr(ja, "スマホに知らせる"), tr(ja, "利用者のスマートフォンに、ひとことと、できたファイルを知らせる。答えは待たない。") + pg,
			shape([]string{"message"}, schema{"message": words(tr(ja, "何ができたか、何が終わったか。1文で書く")), "paths": pathList}),
			schema{"readOnlyHint": true, "openWorldHint": false}, (*mcp).show},
		{"mado_link", tr(ja, "スマホで開けるリンク"), tr(ja, "PCのファイル、フォルダ、動いている開発サーバーの画面を、利用者がスマートフォンで開けるリンクにする。返答には、出力をそのまま貼る。"),
			shape([]string{"paths"}, schema{"paths": schema{"type": "array", "items": schema{"type": "string"}, "description": tr(ja, "絶対パス。/a/main.go:42 のように行も指せる。開発サーバーは http://localhost:5173/cart のように書く")}}),
			schema{"readOnlyHint": true, "openWorldHint": false}, (*mcp).link},
		{"mado_read", tr(ja, "届いた答えを読む"), tr(ja, "mado_ask が待つのをやめた後に届いた答えと、HTMLに利用者が入力した内容を読む。どちらも省くと、まだ読んでいない答えをすべて返す。"),
			shape([]string{}, schema{"id": words(tr(ja, "mado_ask が返した番号。答えが届くまで、続けて待つ")), "page": words(tr(ja, "HTMLの絶対パス。localStorage と mado.send で残した内容を返す"))}),
			schema{"readOnlyHint": true, "openWorldHint": false}, (*mcp).read},
	}
}

type mcp struct {
	pc         *PC
	agent      string
	talk, dir  string
	wait       int
	keep       *Keeper
	named      func(string) string
	links      func([]string) ([]string, error)
	outMu      sync.Mutex
	out        io.Writer
	callMu     sync.Mutex
	calls      map[string]context.CancelFunc
	background sync.WaitGroup
}

func runMCP(dir string, c *Config, home string, args []string) error {
	ja := cliJa()
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	agent := fs.String("a", "", tr(ja, "AIの名前。省くと、相手が名乗った名前を使う"))
	wait := fs.Int("t", shortWait, tr(ja, "答えを待つ秒数"))
	_ = fs.Parse(args)
	pc, err := newPC(dir, c)
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	fence := newFence(dir, c, home)
	talk := make([]byte, 6)
	rand.Read(talk)
	m := &mcp{pc: pc, agent: *agent, talk: hex.EncodeToString(talk), dir: fence.named(clean(cwd)), named: fence.named, wait: *wait, keep: &Keeper{dir: filepath.Join(dir, "data", "kept")},
		links: func(p []string) ([]string, error) { return phoneLinks(dir, c, home, p, true) }, out: os.Stdout, calls: map[string]context.CancelFunc{}}
	return m.listen(os.Stdin)
}

type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// listen は、1行に1つ届くJSONを読む。道具は答えを待つことがあるので、それぞれ別に動かす。
func (m *mcp) listen(in io.Reader) error {
	ctx, stop := context.WithCancel(context.Background())
	defer m.background.Wait()
	defer stop()
	r := bufio.NewReader(in)
	for {
		line, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var q message
			if bad := json.Unmarshal(line, &q); bad != nil {
				m.fail(json.RawMessage("null"), -32700, bad.Error())
			} else {
				m.take(ctx, q)
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (m *mcp) send(v schema) {
	v["jsonrpc"] = "2.0"
	m.outMu.Lock()
	defer m.outMu.Unlock()
	if _, err := m.out.Write(append(rawJSON(v), '\n')); err != nil {
		log.Print(err)
	}
}

func (m *mcp) fail(id json.RawMessage, code int, text string) {
	m.send(schema{"id": id, "error": schema{"code": code, "message": text}})
}

func (m *mcp) take(ctx context.Context, q message) {
	ja := cliJa()
	switch q.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string
			ClientInfo      struct{ Name string }
		}
		_ = json.Unmarshal(q.Params, &p) // 名乗らない相手とも、既定の版で話す
		if !slices.Contains([]string{"2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25"}, p.ProtocolVersion) {
			p.ProtocolVersion = "2025-06-18"
		}
		m.agent = cmpOr(m.agent, p.ClientInfo.Name)
		m.send(schema{"id": q.ID, "result": schema{"protocolVersion": p.ProtocolVersion, "capabilities": schema{"tools": schema{}}, "serverInfo": schema{"name": "mado", "title": "mado", "version": version}, "instructions": tr(ja, guide)}})
		m.background.Go(func() {
			if err := m.pc.call(ctx, "hello", nil, nil); err != nil && ctx.Err() == nil {
				log.Print(err)
			}
		})
	case "ping":
		m.send(schema{"id": q.ID, "result": schema{}})
	case "tools/list":
		m.send(schema{"id": q.ID, "result": schema{"tools": mcpTools(ja)}})
	case "tools/call":
		m.callTool(ctx, q)
	case "notifications/cancelled":
		var p struct{ RequestID json.RawMessage }
		if json.Unmarshal(q.Params, &p) == nil {
			m.callMu.Lock()
			if cancel := m.calls[string(p.RequestID)]; cancel != nil {
				cancel()
			}
			m.callMu.Unlock()
		}
	default:
		if q.ID != nil {
			m.fail(q.ID, -32601, tr(ja, "ない命令です: ")+q.Method)
		}
	}
}

func (m *mcp) callTool(ctx context.Context, q message) {
	ja := cliJa()
	var p struct {
		Name      string
		Arguments toolArgs
		Meta      struct{ ProgressToken json.RawMessage } `json:"_meta"`
	}
	if err := json.Unmarshal(q.Params, &p); err != nil {
		m.fail(q.ID, -32602, err.Error())
		return
	}
	list := mcpTools(ja)
	i := slices.IndexFunc(list, func(t tool) bool { return t.Name == p.Name })
	if i < 0 {
		m.fail(q.ID, -32602, tr(ja, "ない道具です: ")+p.Name)
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	id := string(q.ID)
	m.callMu.Lock()
	m.calls[id] = cancel
	m.callMu.Unlock()
	beats := 0
	p.Arguments.beat = func() {
		if beats++; p.Meta.ProgressToken != nil {
			m.send(schema{"method": "notifications/progress", "params": schema{"progressToken": p.Meta.ProgressToken, "progress": beats, "message": tr(ja, "スマホの答えを待っています")}})
		}
	}
	m.background.Go(func() {
		defer func() {
			cancel()
			m.callMu.Lock()
			delete(m.calls, id)
			m.callMu.Unlock()
		}()
		out, err := list[i].do(m, ctx, p.Arguments)
		if ctx.Err() != nil { // 取り消された呼び出しには、何も返さない決まり
			return
		}
		if err != nil {
			out = errText(ja, err)
		} else if p.Name != "mado_read" {
			if late, err := m.left(ctx); err != nil {
				log.Print(err)
			} else if late != "" {
				out += tr(ja, "\n\n前の質問への答えが、スマホから届いている。\n") + late
			}
		}
		m.send(schema{"id": q.ID, "result": schema{"content": []schema{{"type": "text", "text": out}}, "isError": err != nil}})
	})
}

func (m *mcp) left(ctx context.Context) (string, error) {
	var late []string
	err := m.pc.call(ctx, "left?"+url.Values{"talk": {m.talk}, "dir": {m.dir}}.Encode(), nil, &late)
	return strings.Join(late, "\n"), err
}

func (m *mcp) put(ctx context.Context, c *Card) error {
	c.Agent, c.Talk, c.Dir = m.agent, m.talk, m.dir
	return m.pc.call(ctx, "card", c, c)
}

func (m *mcp) ask(ctx context.Context, a toolArgs) (string, error) {
	c := Card{Ask: true, Text: strings.TrimSpace(a.Question), Many: a.Multiple}
	if c.Text == "" {
		return "", errors.New(tr(cliJa(), "question に、聞きたいことを書いてください"))
	}
	for _, o := range a.Options {
		c.Items = append(c.Items, Item{Name: o.Label, Path: m.abs(o.Path)})
	}
	if err := m.put(ctx, &c); err != nil {
		return "", err
	}
	return m.await(ctx, c.ID, a.beat)
}

func (m *mcp) show(ctx context.Context, a toolArgs) (string, error) {
	ja := cliJa()
	c := Card{Text: cmpOr(strings.TrimSpace(a.Message), tr(ja, "できました"))}
	for _, p := range a.Paths {
		c.Items = append(c.Items, Item{Path: m.abs(p)})
	}
	if err := m.put(ctx, &c); err != nil {
		return "", err
	}
	if len(a.Paths) == 0 {
		return tr(ja, "スマホに知らせた。"), nil
	}
	l, err := m.links(a.Paths)
	return tr(ja, "スマホに知らせた。返答には、次のリンクを貼る。\n") + strings.Join(l, "\n"), err
}

func (m *mcp) link(_ context.Context, a toolArgs) (string, error) {
	ja := cliJa()
	if len(a.Paths) == 0 {
		return "", errors.New(tr(ja, "paths に、絶対パスか http://localhost のURLを書いてください"))
	}
	l, err := m.links(a.Paths)
	if err != nil && len(l) > 0 { // 開けるものだけでも渡す
		return strings.Join(l, "\n") + tr(ja, "\n\n開けないもの\n") + err.Error(), nil
	}
	return strings.Join(l, "\n"), err
}

func (m *mcp) read(ctx context.Context, a toolArgs) (string, error) {
	switch {
	case a.ID != "":
		return m.await(ctx, a.ID, a.beat)
	case a.Page != "":
		v, err := dataOf(m.keep, m.abs(a.Page))
		return string(rawJSON(v)), err
	}
	late, err := m.left(ctx)
	return cmpOr(late, tr(cliJa(), "まだ読んでいない答えはない。")), err
}

func (m *mcp) abs(p string) string {
	if p = filepath.ToSlash(p); p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = in(m.dir, p)
	}
	return m.named(clean(p))
}

// await は、答えが届くまで待つ。サーバーが入れ替わっても、質問は残っているので待ち直す。
func (m *mcp) await(ctx context.Context, id string, beat func()) (string, error) {
	ja := cliJa()
	end := time.Now().Add(time.Duration(m.wait) * time.Second)
	for {
		left := int((time.Until(end) + time.Second - 1) / time.Second) // 端数は切り上げ、必ず一度は聞く
		if left <= 0 {
			return trf(ja, "まだ答えがない(番号 %s)。進められる作業があれば先に進め、mado_read にこの番号を渡して続けて待つ。待たずに返答を終えるなら、スマホで答えた後に、この会話へひとこと送ってもらうよう利用者に伝える。", id), nil
		}
		var a *Answer
		err := m.pc.call(ctx, "wait?id="+url.QueryEscape(id)+"&t="+strconv.Itoa(min(left, 20)), nil, &a)
		if a != nil {
			return a.format(ja), nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(err, errAway) {
			time.Sleep(2 * time.Second)
		} else if err != nil {
			return "", err
		}
		beat()
	}
}

// PC は、同じPCで動いている mado サーバーへの口。
type PC struct{ listen, key string }

func newPC(dir string, c *Config) (*PC, error) {
	key, err := os.ReadFile(filepath.Join(dir, "data", "key"))
	if err != nil {
		return nil, fmt.Errorf(tr(cliJa(), "mado setup がまだ済んでいません: %w"), err)
	}
	return &PC{c.Listen, (&Server{key: key}).pcKey()}, nil
}

var errAway = errors.New("mado が動いていません。mado setup でもう一度動かすよう、利用者に伝えてください")

func (pc *PC) call(ctx context.Context, name string, in, out any) error {
	var body io.Reader
	method := "GET"
	if in != nil {
		method, body = "POST", bytes.NewReader(rawJSON(in))
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+pc.listen+"/pc/"+name, body)
	if err != nil {
		return err
	}
	req.Header.Set(pcHeader, pc.key)
	req.Header.Set("Accept-Language", cliLang())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return awayError{err}
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return awayError{err}
	}
	if res.StatusCode != http.StatusOK {
		return errors.New(strings.TrimSpace(string(b)))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}
