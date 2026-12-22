# AI and mado protocol

mado talks to AI agents through MCP (Model Context Protocol), the standard interface for giving tools to AI. Whether you run an agent from T3 Code, a terminal, or an editor, everything arrives in mado in the same format.

## Overall flow

| Direction | Mechanism | Payload |
|---|---|---|
| AI → PC | `mado mcp` tools | Questions, results |
| PC → Phone | `/api/desk`, `/api/news` | Active questions and results, new notifications |
| Phone → PC | `/api/answer` | Selected option, text reply |
| PC → AI | `mado mcp` tool result | User's reply |

## Tools exposed to AI

When an AI app starts a session, it launches `mado mcp` and communicates over stdio. Tool descriptions and guidance on when to use them are delivered at the same time.

| Tool | Purpose |
|---|---|
| `mado_ask` | Show a question and options on the phone and wait for a reply |
| `mado_show` | Send a short note and finished files for review |
| `mado_link` | Convert files or running dev servers into links that open on the phone |
| `mado_read` | Read replies that arrived later and input saved from HTML pages |

## Connecting AI tools

Running `mado agents on` detects supported AI tools on your PC and registers mado. Existing config files are backed up alongside the original before editing. For Claude Code, registration uses `claude mcp add`. Run `mado agents off` to unregister.

For other AI tools, register the MCP server as:

```json
{ "command": "mado", "args": ["mcp", "-a", "AI name", "-t", "50"] }
```

`-a` sets the name displayed in mado. `-t` sets how many seconds to wait for a reply; keep it shorter than your AI app's tool timeout (defaults to 50 seconds).

## How replies get back to AI

1. If you reply while `mado_ask` is waiting, your reply is returned directly as the tool result. The wait duration is 55 minutes for Claude Code, Codex, Gemini CLI, Grok, and Pi, and 50 seconds for other clients.
2. When `mado_ask` stops waiting, it returns an ID. The AI can pass that ID to `mado_read` to keep waiting.
3. Any reply not picked up either way is attached to the next mado tool result from an AI running in the same folder. If you don't want to wait, tap **Copy and open AI app** on the reply screen and paste it into your AI app.

To send a value from inside an HTML page, call `window.mado.send(value)`.

## Notifications

`/api/news?since=<seq>` returns notifications newer than `<seq>`. Sequence numbers strictly increase, so notifications missed while disconnected are delivered later. Event types are `ask` (question), `show` (results), and `gone` (dismiss a previous notification).

mado does not use Google push services. Notification content travels only between your PC and your phone. Delivery speed depends on your app setting:

| Setting | Connection behavior | Delivery latency |
|---|---|---|
| Auto | Stays connected for 2 hours after the last AI interaction with mado, or while an unanswered question is open (up to 12 hours). Otherwise checks roughly every 15 minutes | Instant while connected; ~15 minutes otherwise, and longer when the device stays idle |
| Always | Stays connected continuously | Instant |
| Off | Does not connect | No notifications |

## Security boundaries

- URLs under `/pc/` are accepted only from the local PC, and only from processes that can read `data/key`.
- Commands runnable from the phone are limited to `scripts` defined in `package.json`. Arbitrary commands cannot be sent.
- Replies appear inside the AI conversation as user input, so only devices allowed in `config.json` can submit answers.
