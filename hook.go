package main

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"time"
)

// 主なAIのCLIは、動きに合わせてコマンドを呼び、標準入力にJSONを渡す仕組み(フック)を持つ。
// 形は Claude Code のものが事実上の共通形で、ほかは名前が少し違うだけ。その違いを、このファイルの表だけで吸収する。

type What string

const (
	Asked    What = "asked"    // 人が頼んだ
	Used     What = "used"     // 道具を使った
	Blocked  What = "blocked"  // 人の返事を待っている
	Finished What = "finished" // 頼まれたことが終わった
	Ended    What = "ended"    // 会話を閉じた
)

// Event は、どのAIでも同じ形に直した1つの動き。
type Event struct {
	Agent   string
	Session string
	What    What
	Dir     string
	Title   string
	Text    string // 使った道具の中身か、終わりの返事か、待っている理由
	Files   []string
	Child   bool // 手分けした先のAIからの動き
	At      int64
}

// 名前は小文字にして、記号を除いて比べる。
var whats = map[string]What{
	"userpromptsubmit": Asked, "beforeagent": Asked, "beforesubmitprompt": Asked, "preinvocation": Asked,
	"pretooluse": Used, "posttooluse": Used, "beforetool": Used, "aftertool": Used, "posttoolusefailure": Used,
	"permissionrequest": Blocked, "elicitation": Blocked, "elicitationresult": Used,
	"stop": Finished, "afteragent": Finished, "stopfailure": Finished, "stopcancelled": Finished, "interrupt": Finished,
	"sessionend": Ended,
}

// 人に聞くための道具。使い始めたら、答えを待っている。
var askTools = map[string]bool{"askuserquestion": true, "exitplanmode": true, "askuser": true, "requestuserinput": true, "askfollowupquestion": true}

// 書き換えない道具。触ったファイルに数えない。
var readTools = map[string]bool{"read": true, "readfile": true, "grep": true, "glob": true, "ls": true, "listdir": true, "viewfile": true, "search": true, "find": true, "grepsearch": true, "listdirectory": true}

func plain(s string) string {
	return strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(s))
}

type payload map[string]any

func (p payload) str(keys ...string) string {
	for _, k := range keys {
		if s, ok := p[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func (p payload) sub(keys ...string) payload {
	for _, k := range keys {
		switch v := p[k].(type) {
		case map[string]any:
			return v
		case string: // 道具の引数を、JSONの文字列のまま渡すものがある
			var m map[string]any
			if json.Unmarshal([]byte(v), &m) == nil && m != nil {
				return m
			}
		}
	}
	return payload{}
}

var (
	patched = regexp.MustCompile(`(?m)^\*\*\* (?:Add|Update) File: (.+)$`)
	wrapped = regexp.MustCompile(`(?s)<([a-z][\w-]*)(?:\s[^>]*)?>.*?</([a-z][\w-]*)>`)
)

// readHook は、フックに渡されたJSONを Event に直す。知らせる必要のない動きなら ok が false になる。
func readHook(agent, name string, raw []byte) (e Event, ok bool) {
	var p payload
	if json.Unmarshal(bytes.TrimSpace(raw), &p) != nil {
		return e, false
	}
	name = plain(cmpOr(p.str("hook_event_name", "hookEventName", "event"), name))
	switch { // 設定を分け合うAIがあるので、名乗りは中身から決める
	case p["cursor_version"] != nil:
		agent = "cursor"
	case p["workspaceRoot"] != nil && p["hookEventName"] != nil:
		agent = "grok"
	}
	call := p.sub("toolCall")
	tool := plain(cmpOr(p.str("tool_name", "toolName"), call.str("name")))
	args := p.sub("tool_input", "toolInput", "input")
	if len(call) > 0 {
		args = call.sub("args")
	}
	e = Event{
		Agent:   agent,
		Session: p.str("rootConversationId", "session_id", "sessionId", "conversation_id", "conversationId"),
		What:    whats[name],
		Dir:     p.str("cwd", "workspaceRoot"),
		Title:   p.str("session_title", "sessionTitle"),
		At:      time.Now().UnixMilli(),
	}
	if e.Dir == "" {
		for _, k := range []string{"workspacePaths", "workspace_roots"} {
			if l, _ := p[k].([]any); len(l) > 0 {
				e.Dir, _ = l[0].(string)
			}
		}
	}
	child := p.str("conversationId")
	e.Child = p.str("agent_id", "agentId") != "" || child != "" && child != e.Session
	if e.Session == "" {
		return e, false
	}
	switch e.What {
	case Asked:
		if n, _ := p["invocationNum"].(float64); n > 0 { // 考えるたびに呼ばれるもの。頼まれたのは最初の1回だけ
			e.What = Used
			break
		}
		ask := wrapped.ReplaceAllString(p.str("prompt", "lastUserInput", "user_prompt"), " ")
		if line := firstLine(ask); line != "" && e.Title == "" {
			e.Title = line
		}
	case Used:
		if askTools[tool] && strings.HasPrefix(name, "pre") || askTools[tool] && name == "beforetool" {
			e.What = Blocked
			e.Text = cmpOr(question(args), "質問しています")
			break
		}
		e.Text = cmpOr(args.str("description"), cmpOr(args.str("command", "CommandLine", "cmd"), args.str("query", "url", "pattern")))
		if !readTools[tool] && !strings.HasPrefix(name, "pre") && name != "beforetool" {
			if f := args.str("file_path", "filePath", "notebook_path", "path", "Path", "TargetFile", "AbsolutePath"); f != "" {
				e.Files = append(e.Files, f)
			}
			for _, m := range patched.FindAllStringSubmatch(args.str("command", "input", "patch"), -1) {
				e.Files = append(e.Files, strings.TrimSpace(m[1]))
			}
		}
		if len(e.Files) > 0 {
			e.Text = e.Files[0][strings.LastIndex(e.Files[0], "/")+1:]
		}
	case Blocked:
		e.Text = cmpOr(args.str("description"), cmpOr(args.str("command", "CommandLine", "file_path", "path"), p.str("message")))
		if e.Text = strings.TrimSpace(e.Text); e.Text != "" {
			e.Text = "許可を待っています: " + e.Text
		}
	case Finished:
		if idle, has := p["fullyIdle"].(bool); has && !idle {
			return e, false
		}
		e.Text = p.str("last_assistant_message", "lastAssistantMessage", "prompt_response", "error")
	case Ended:
	default:
		return e, false
	}
	return e, true
}

func question(args payload) string {
	if l, _ := args["questions"].([]any); len(l) > 0 {
		if q, ok := l[0].(map[string]any); ok {
			return payload(q).str("question", "header")
		}
	}
	return args.str("question", "prompt")
}

func firstLine(s string) string {
	for line := range strings.Lines(s) {
		if line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#>*- ")); line != "" {
			return line
		}
	}
	return ""
}

// hook は、AIのCLIから呼ばれる。AIの仕事を決して止めないよう、失敗しても黙って終わる。
func hook(pc *PC, args []string, in io.Reader, out io.Writer) {
	agent, name := "ai", ""
	if len(args) > 0 {
		agent = args[0]
	}
	if len(args) > 1 {
		name = args[1]
	}
	if agent == "antigravity" { // 何も返さないと、失敗として記録される
		defer io.WriteString(out, "{}\n")
	}
	raw, err := io.ReadAll(io.LimitReader(in, 16<<20))
	if err != nil {
		return
	}
	e, ok := readHook(agent, name, raw)
	if !ok {
		return
	}
	var answers []string
	if pc.call(2*time.Second, "hook", e, &answers) == nil && len(answers) > 0 && agent != "antigravity" {
		io.WriteString(out, strings.Join(answers, "\n\n")+"\n") // 頼むときに呼ばれたフックの出力は、AIへの言葉に足される
	}
}
