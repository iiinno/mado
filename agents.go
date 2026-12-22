package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// AIのCLIそれぞれの設定に、mado hook を呼ぶ1行を足す。元の設定の並びと中身は変えず、書き換える前に控えを残す。

// agentTool は、1つのAIの設定の書き方。
type agentTool struct {
	id, name string
	home     string // これがあれば、このAIを使っているとみなす
	file     string
	key      string // 設定の中で、フックを並べている場所。空なら、ファイル全体を mado が持つ
	own      bool   // key の下に、名前を付けてまとめて置く形(Antigravity)
	events   []hookOn
	note     string
	body     string // ファイルごと置くときの中身
}

type hookOn struct {
	event, match string
	quiet        bool // AIを待たせずに裏で動かす。対応していないAIでは無視される
	flat         bool // matcher で分けない書き方
}

//go:embed agents/pi.ts
var piExtension string

var claudeEvents = []hookOn{
	{event: "UserPromptSubmit"},
	{event: "PreToolUse", match: "Bash|AskUserQuestion|ExitPlanMode|Agent|Task", quiet: true},
	{event: "PostToolUse", quiet: true},
	{event: "PermissionRequest"},
	{event: "Stop"},
	{event: "StopFailure"},
	{event: "SessionEnd"},
}

var agentTools = []agentTool{
	{id: "claude", name: "Claude Code", home: ".claude", file: ".claude/settings.json", key: "hooks", events: claudeEvents, note: "Cursor もこの設定を読みます"},
	{id: "codex", name: "Codex", home: ".codex", file: ".codex/hooks.json", key: "hooks", events: []hookOn{{event: "UserPromptSubmit"}, {event: "PostToolUse", quiet: true}, {event: "PermissionRequest"}, {event: "Stop"}}, note: "Codex を開いて /hooks で許可すると、動き始めます"},
	{id: "gemini", name: "Gemini CLI", home: ".gemini/settings.json", file: ".gemini/settings.json", key: "hooks", events: []hookOn{{event: "BeforeAgent"}, {event: "AfterTool", match: "*"}, {event: "AfterAgent"}, {event: "SessionEnd"}}},
	{id: "antigravity", name: "Antigravity", home: ".gemini/antigravity", file: ".gemini/config/hooks.json", key: "mado", own: true, events: []hookOn{{event: "PreInvocation", flat: true}, {event: "PostToolUse", match: "*"}, {event: "Stop", flat: true}}},
	{id: "grok", name: "Grok", home: ".grok", file: ".grok/hooks/mado.json", key: "hooks", events: append(claudeEvents[:len(claudeEvents):len(claudeEvents)], hookOn{event: "StopCancelled"})},
	{id: "pi", name: "Pi", home: ".pi/agent", file: ".pi/agent/extensions/mado.ts", body: piExtension},
}

// object は、キーの並びを保つJSONのオブジェクト。利用者の設定を書き換えるとき、触らない所を元のまま残すために使う。
type object []field
type field struct {
	key string
	val json.RawMessage
}

func (o *object) UnmarshalJSON(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return errors.New("設定がJSONのオブジェクトではありません")
	}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return err
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return err
		}
		*o = append(*o, field{k.(string), v})
	}
	_, err := dec.Token()
	return err
}

func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(rawJSON(f.key))
		b.WriteByte(':')
		b.Write(f.val)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// rawJSON は、< や & を \u003c のように書き換えずにJSONにする。
func rawJSON(v any) json.RawMessage {
	if o, ok := v.(object); ok {
		b, _ := o.MarshalJSON()
		return b
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return bytes.TrimSpace(b.Bytes())
}

func (o object) get(key string) json.RawMessage {
	for _, f := range o {
		if f.key == key {
			return f.val
		}
	}
	return nil
}

func (o *object) set(key string, v json.RawMessage) {
	for i := range *o {
		if (*o)[i].key == key {
			if v == nil {
				*o = append((*o)[:i], (*o)[i+1:]...)
			} else {
				(*o)[i].val = v
			}
			return
		}
	}
	if v != nil {
		*o = append(*o, field{key, v})
	}
}

func (t *agentTool) command(bin string) string {
	return "'" + strings.ReplaceAll(bin, "'", `'\''`) + "' hook " + t.id
}

func (t *agentTool) entry(bin string, h hookOn) json.RawMessage {
	run := object{{"type", rawJSON("command")}, {"command", rawJSON(t.command(bin) + " " + h.event)}, {"timeout", rawJSON(5)}}
	if h.quiet && !t.own {
		run.set("async", rawJSON(true))
	}
	if h.flat {
		return rawJSON(run)
	}
	out := object{}
	if h.match != "" {
		out.set("matcher", rawJSON(h.match))
	}
	out.set("hooks", rawJSON([]json.RawMessage{rawJSON(run)}))
	return rawJSON(out)
}

func ours(entry json.RawMessage) bool {
	return bytes.Contains(entry, []byte("mado' hook ")) || bytes.Contains(entry, []byte(`mado\u0027 hook `))
}

// edit は、mado の行を外してから、on なら入れ直す。何度行っても同じ形になる。
func (t *agentTool) edit(src []byte, bin string, on bool) ([]byte, error) {
	root := object{}
	if len(bytes.TrimSpace(src)) > 0 {
		if err := json.Unmarshal(src, &root); err != nil {
			return nil, err
		}
	}
	hooks := object{}
	if raw := root.get(t.key); raw != nil && !t.own {
		if err := json.Unmarshal(raw, &hooks); err != nil {
			return nil, err
		}
		for _, f := range append(object{}, hooks...) {
			var list, left []json.RawMessage
			if json.Unmarshal(f.val, &list) != nil {
				continue
			}
			for _, e := range list {
				if !ours(e) {
					left = append(left, e)
				}
			}
			if len(left) == 0 {
				hooks.set(f.key, nil)
			} else if len(left) < len(list) {
				hooks.set(f.key, rawJSON(left))
			}
		}
	}
	if on {
		for _, h := range t.events {
			var list []json.RawMessage
			if raw := hooks.get(h.event); raw != nil {
				if err := json.Unmarshal(raw, &list); err != nil {
					return nil, err
				}
			}
			hooks.set(h.event, rawJSON(append(list, t.entry(bin, h))))
		}
	}
	if len(hooks) == 0 {
		root.set(t.key, nil)
	} else {
		root.set(t.key, rawJSON(hooks))
	}
	if len(root) == 0 {
		return nil, nil
	}
	var b bytes.Buffer
	if err := json.Indent(&b, rawJSON(root), "", "  "); err != nil {
		return nil, err
	}
	b.WriteByte('\n')
	return b.Bytes(), nil
}

func (t *agentTool) want(src []byte, bin string, on bool) ([]byte, error) {
	if t.body == "" {
		return t.edit(src, bin, on)
	}
	if !on {
		return nil, nil
	}
	return []byte(strings.ReplaceAll(t.body, "{{BIN}}", bin)), nil
}

func agents(home, bin, mode string, out io.Writer) error {
	if mode != "" && mode != "on" && mode != "off" {
		return errors.New("mado agents の後には、on か off を書いてください")
	}
	bad := 0
	for _, t := range agentTools {
		if _, err := os.Stat(filepath.Join(home, t.home)); err != nil {
			continue
		}
		file := filepath.Join(home, t.file)
		if real, err := filepath.EvalSymlinks(file); err == nil {
			file = real // 設定を別の場所で管理していても、リンクは壊さない
		}
		src, err := os.ReadFile(file)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		have := ours(src) || t.body != "" && len(src) > 0
		if mode != "" {
			next, err := t.want(src, bin, mode == "on")
			if err == nil && !bytes.Equal(next, src) {
				err = replace(file, src, next)
			}
			if err != nil {
				fmt.Fprintf(out, "✗ %s: %v (%s)\n", t.name, err, file)
				bad++
				continue
			}
			have = mode == "on"
		}
		state := "届きません"
		if have {
			state = "届きます"
			if t.note != "" {
				state += "。" + t.note
			}
		}
		fmt.Fprintf(out, "%-12s %s\n", t.name, state)
	}
	if mode == "" {
		fmt.Fprintln(out, "\nmado agents on で、すべてのAIの様子が届くようになります。すでに開いている会話には、開き直してから効きます。")
	}
	if bad > 0 {
		return fmt.Errorf("%d件を書き換えられませんでした", bad)
	}
	return nil
}

func replace(file string, old, next []byte) error {
	if next == nil {
		if old == nil {
			return nil
		}
		return os.Remove(file)
	}
	mode := fs.FileMode(0o600)
	if info, err := os.Stat(file); err == nil {
		mode = info.Mode().Perm()
		if !ours(old) { // 最初に手を入れる前の形を残す
			if err := os.WriteFile(file+".mado-"+time.Now().Format("20060102-150405"), old, mode); err != nil {
				return err
			}
		}
	} else if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp := file + ".mado-tmp"
	if err := os.WriteFile(tmp, next, mode); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}
