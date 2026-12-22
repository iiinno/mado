package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

// AIのCLIそれぞれの設定に、mado を MCP サーバーとして足す。元の設定の並びと中身は変えず、書き換える前に控えを残す。

// agentTool は、1つのAIの設定の書き方。
type agentTool struct {
	id, name string
	home     string // これがあれば、このAIを使っているとみなす
	file     string
	path     []string // JSONの中で、MCPサーバーを並べている場所。空なら TOML
	extra    object   // command と args のほかに書くもの
	long     bool     // 道具の応答を1時間近く待つ。そう設定できるか、初めからそう決まっているAIだけ
}

var agentTools = []agentTool{
	{id: "claude", name: "Claude Code", home: ".claude", file: ".claude.json", path: []string{"mcpServers"}, long: true},
	{id: "codex", name: "Codex", home: ".codex", file: ".codex/config.toml", extra: object{{"tool_timeout_sec", rawJSON(longWait + 60)}}, long: true},
	{id: "gemini", name: "Gemini CLI", home: ".gemini/settings.json", file: ".gemini/settings.json", path: []string{"mcpServers"}, extra: object{{"timeout", rawJSON((longWait + 60) * 1000)}}, long: true},
	{id: "antigravity", name: "Antigravity", home: ".gemini/antigravity", file: ".gemini/config/mcp_config.json", path: []string{"mcpServers"}},
	{id: "grok", name: "Grok", home: ".grok", file: ".grok/config.toml", extra: object{{"tool_timeout_sec", rawJSON(longWait + 60)}}, long: true},
	{id: "pi", name: "Pi", home: ".pi/agent", file: ".pi/agent/mcp.json", path: []string{"mcpServers"}, extra: object{{"timeout", rawJSON(longWait + 60)}}, long: true},
	{id: "cursor", name: "Cursor", home: ".cursor", file: ".cursor/mcp.json", path: []string{"mcpServers"}},
	{id: "zcode", name: "ZCode", home: ".zcode/cli", file: ".zcode/cli/config.json", path: []string{"mcp", "servers"}, extra: object{{"type", rawJSON("stdio")}}},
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
		return errors.New(tr(cliJa(), "設定がJSONのオブジェクトではありません"))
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

func (t *agentTool) args() []string {
	a := []string{"mcp", "-a", t.id}
	if t.long {
		a = append(a, "-t", fmt.Sprint(longWait))
	}
	return a
}

func (t *agentTool) entry(bin string) object {
	return append(object{{"command", rawJSON(bin)}, {"args", rawJSON(t.args())}}, t.extra...)
}

// edit は、mado の分を外してから、on なら入れ直す。何度行っても同じ形になる。
func (t *agentTool) edit(src []byte, bin string, on bool) ([]byte, error) {
	if t.path == nil {
		return t.editTOML(src, bin, on), nil
	}
	root := object{}
	if len(bytes.TrimSpace(src)) > 0 {
		if err := json.Unmarshal(src, &root); err != nil {
			return nil, err
		}
	}
	var entry json.RawMessage
	if on {
		entry = rawJSON(t.entry(bin))
	}
	if err := put(&root, append(slices.Clone(t.path), "mado"), entry); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := json.Indent(&b, rawJSON(root), "", "  "); err != nil {
		return nil, err
	}
	b.WriteByte('\n')
	return b.Bytes(), nil
}

// put は、入れ子の中の1か所だけを書き換える。v が nil なら消し、それで空になった入れ物も消す。
func put(o *object, path []string, v json.RawMessage) error {
	if len(path) == 1 {
		o.set(path[0], v)
		return nil
	}
	in := object{}
	if raw := o.get(path[0]); raw != nil {
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
	}
	if err := put(&in, path[1:], v); err != nil {
		return err
	}
	if len(in) == 0 {
		o.set(path[0], nil)
	} else {
		o.set(path[0], rawJSON(in))
	}
	return nil
}

var tomlTable = regexp.MustCompile(`(?m)^[ \t]*\[`)

func (t *agentTool) editTOML(src []byte, bin string, on bool) []byte {
	head := []byte("[mcp_servers.mado]\n")
	if i := bytes.Index(append([]byte("\n"), src...), append([]byte("\n"), head...)); i >= 0 {
		end := len(src)
		for _, m := range tomlTable.FindAllIndex(src[i+len(head):], -1) {
			at := i + len(head) + m[0]
			if !bytes.HasPrefix(src[at:], []byte("[mcp_servers.mado.")) { // 利用者が足した細かい指定も、mado の分
				end = at
				break
			}
		}
		src = append(bytes.TrimRight(src[:i:i], "\n"), append([]byte("\n"), src[end:]...)...)
	}
	src = bytes.TrimLeft(src, "\n")
	if !on {
		return src
	}
	b := bytes.NewBuffer(bytes.TrimRight(src, "\n"))
	if b.Len() > 0 {
		b.WriteString("\n\n")
	}
	b.Write(head)
	for _, f := range t.entry(bin) { // 文字列と数と、その配列だけなので、JSONの書き方がそのままTOMLになる
		fmt.Fprintf(b, "%s = %s\n", f.key, f.val)
	}
	return b.Bytes()
}

// has は、mado が登録されているかを返す。
func (t *agentTool) has(src []byte) bool {
	if t.path == nil {
		return bytes.Contains(append([]byte("\n"), src...), []byte("\n[mcp_servers.mado]\n"))
	}
	for _, key := range append(slices.Clone(t.path), "mado") {
		o := object{}
		if json.Unmarshal(src, &o) != nil {
			return false
		}
		if src = o.get(key); src == nil {
			return false
		}
	}
	return true
}

// change は、設定を書き換える。Claude Code の設定は、動いている間も本人が書き続けるので、専用の命令に任せる。
func (t *agentTool) change(file string, src []byte, bin string, on bool) error {
	if t.id != "claude" {
		next, err := t.edit(src, bin, on)
		if err != nil || bytes.Equal(next, src) {
			return err
		}
		return t.replace(file, src, next)
	}
	claude, err := exec.LookPath("claude")
	if err != nil {
		return errors.New(tr(cliJa(), "claude コマンドが見つかりません"))
	}
	if t.has(src) {
		if _, err := run(claude, "mcp", "remove", "--scope", "user", "mado"); err != nil {
			return err
		}
	}
	if on {
		_, err = run(claude, append([]string{"mcp", "add", "--scope", "user", "mado", "--", bin}, t.args()...)...)
	}
	return err
}

func agents(home, bin, mode string, out io.Writer) error {
	ja := cliJa()
	if mode != "" && mode != "on" && mode != "off" {
		return errors.New(tr(ja, "mado agents の後には、on か off を書いてください"))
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
		have := t.has(src)
		if on := mode == "on"; mode != "" && (on || have) {
			if err := t.change(file, src, bin, on); err != nil {
				fmt.Fprintf(out, "✗ %s: %v (%s)\n", t.name, err, file)
				bad++
				continue
			}
			have = on
		}
		state := tr(ja, "つながっていません")
		if have {
			state = tr(ja, "つながっています")
		}
		fmt.Fprintf(out, "%-12s %s\n", t.name, state)
	}
	switch mode {
	case "on":
		fmt.Fprintln(out, tr(ja, "\n新しく始める会話から使えます。"))
	case "":
		fmt.Fprintf(out, tr(ja, "\nmado agents on で、すべてのAIにつなぎます。ほかのAIには、MCPサーバーとして %s mcp を登録してください。\n"), bin)
	}
	if bad == 1 {
		return errors.New(tr(ja, "1件を書き換えられませんでした"))
	}
	if bad > 1 {
		return errors.New(trf(ja, "%d件を書き換えられませんでした", bad))
	}
	return nil
}

func (t *agentTool) replace(file string, old, next []byte) error {
	mode := fs.FileMode(0o600)
	if info, err := os.Stat(file); err == nil {
		mode = info.Mode().Perm()
		if !t.has(old) { // 最初に手を入れる前の形を残す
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
