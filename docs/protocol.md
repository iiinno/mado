# AIとmadoの約束ごと

madoは、AIの種類にもアプリの種類にも頼らずに、AIの様子を受け取ります。間に入るのは `mado` コマンドだけです。T3 Code、ターミナル、エディタのどこからAIを動かしても、同じ形で届きます。

## 全体の流れ

| 向き | 使うもの | 伝わること |
|---|---|---|
| AIからPC | `mado hook` | 頼まれた、道具を使った、返事を待っている、終わった、会話を閉じた |
| AIからPC | `mado ask`、`mado show` | 質問、できたもの |
| PCからスマートフォン | `/api/desk`、`/api/news` | 今の様子、新しい知らせ |
| スマートフォンからPC | `/api/answer` | 選んだもの、言葉、ページから送った値 |
| PCからAI | `mado ask` の出力、次に頼んだときのフックの出力 | 答え |

## AIの様子

主なAIのコマンドには、動きに合わせて別のコマンドを呼ぶ「フック」があります。madoはそこに `mado hook <AIの名前>` を登録し、標準入力のJSONを読みます。`mado agents on` を実行すると、PCに入っているAIを探して登録します。元の設定は、隣に写しを残してから追加します。`mado agents off` で外せます。

対応しているのは、Claude Code、Codex、Gemini CLI、Antigravity、Grok、Piです。CursorはClaude Codeの設定を読みます。

ほかのAIや自作の道具も、次の5つを渡せば同じように表示できます。

```bash
echo '{"hook_event_name":"UserPromptSubmit","session_id":"会話の番号","cwd":"/作業フォルダ","prompt":"頼まれたこと"}' | mado hook 名前
```

| `hook_event_name` | 意味 | 一緒に渡せるもの |
|---|---|---|
| `UserPromptSubmit` | 頼まれた | `prompt` |
| `PostToolUse` | 道具を使った | `tool_name`、`tool_input` の `file_path` か `command` |
| `PermissionRequest` | 返事を待っている | `message` |
| `Stop` | 終わった | `last_assistant_message` |
| `SessionEnd` | 会話を閉じた | なし |

どの動きにも `session_id` と `cwd` を付けます。同じ `session_id` は、1つの会話として扱います。`mado hook` は、madoが止まっていてもエラーを出さず、2秒以内に終わります。

## 答えが戻る道

1. `mado ask` が待っている間に答えると、その出力としてAIに届きます。
2. 待つのをやめた後に答えると、`mado wait <番号>` で受け取れます。
3. どちらでも受け取らなかった答えは、次に頼んだときに `UserPromptSubmit` のフックの出力として会話に入ります。Antigravityはこの方法を使えないので、`mado wait` で受け取ります。

HTMLの中から答えるときは、`window.mado.send(値)` を使います。

## 知らせ

`/api/news?since=<番号>` は、その番号より後の知らせを返します。番号は増える一方なので、つながっていなかった間の分も後から受け取れます。種類は、`ask`(質問)、`wait`(許可待ち)、`show`(できたもの)、`done`(終わり)、`gone`(前の知らせを消す)です。

Googleの通知サービスは使いません。知らせの内容は、PCとスマートフォンの間だけを通ります。その代わり、届く早さはアプリの設定によって変わります。

| 設定 | つなぎ方 | 届くまで |
|---|---|---|
| おまかせ | madoを離れた後は、AIが動いている間だけつなぐ。それ以外は約15分おきに確かめる | つないでいる間はすぐ。それ以外は15分ほど。端末を長く置いたままにすると、さらに遅れる |
| いつも | つないだままにする | すぐ |
| オフ | つながない | 知らせない |

## 守っていること

- `/pc/` で始まるURLは、PCの中からだけ使えます。`data/key` を読めるプログラムだけが送れます。
- スマートフォンから動かせる命令は、`package.json` の `scripts` に書いてあるものだけです。好きな命令は送れません。
- 答えは、会話の中では利用者の言葉として扱われます。答えられるのは、`config.json` で許可した端末だけです。
