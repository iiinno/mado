package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// isJaHeader は Accept-Language で日本語が最も優先されているかを返す。
func isJaHeader(h string) bool {
	bestLang, bestQ := "", -1.0
	for part := range strings.SplitSeq(h, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		tag, rest, _ := strings.Cut(part, ";")
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag == "" {
			continue
		}
		q := 1.0
		for p := range strings.SplitSeq(rest, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
			if ok && strings.TrimSpace(k) == "q" {
				if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					q = n
				}
			}
		}
		if q > bestQ {
			bestLang, bestQ = tag, q
		}
	}
	return bestQ > 0 && (bestLang == "ja" || strings.HasPrefix(bestLang, "ja-"))
}

func reqJa(r *http.Request) bool { return isJaHeader(r.Header.Get("Accept-Language")) }

// cliJa は環境変数からコマンドと MCP の言語を決める。LC_ALL、LC_MESSAGES、LANG の順で見る。
func cliJa() bool {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			v = strings.ToLower(v)
			return v == "ja" || strings.HasPrefix(v, "ja_") || strings.HasPrefix(v, "ja-")
		}
	}
	return false
}

func cliLang() string {
	if cliJa() {
		return "ja"
	}
	return "en"
}

func tr(ja bool, s string) string {
	if ja {
		return s
	}
	if out, ok := enText[s]; ok {
		return out
	}
	return s
}

func trf(ja bool, s string, a ...any) string { return fmt.Sprintf(tr(ja, s), a...) }

type serverOffError struct{ port int }

func (e serverOffError) Error() string { return trf(cliJa(), "localhost:%d は動いていません", e.port) }
func (e serverOffError) Unwrap() error { return errNoServer }

type gateFullError struct{ n int }

func (e gateFullError) Error() string {
	return trf(cliJa(), "同時に開ける開発サーバーは%dつまでです。使っていないものをPCで止めてください", e.n)
}

type scanServersError struct{ err error }

func (e scanServersError) Error() string { return trf(cliJa(), "動いているサーバーを調べられません: %v", e.err) }
func (e scanServersError) Unwrap() error { return e.err }

type awayError struct{ err error }

func (e awayError) Error() string { return fmt.Sprintf("%s (%v)", tr(cliJa(), errAway.Error()), e.err) }
func (e awayError) Unwrap() error { return errAway }

// errText は、mado が作ったエラーを要求の言語に直して返す。
func errText(ja bool, err error) string {
	var off serverOffError
	if errors.As(err, &off) {
		return trf(ja, "localhost:%d は動いていません", off.port)
	}
	var full gateFullError
	if errors.As(err, &full) {
		return trf(ja, "同時に開ける開発サーバーは%dつまでです。使っていないものをPCで止めてください", full.n)
	}
	var scan scanServersError
	if errors.As(err, &scan) {
		return trf(ja, "動いているサーバーを調べられません: %v", scan.err)
	}
	var aw awayError
	if errors.As(err, &aw) {
		return fmt.Sprintf("%s (%v)", tr(ja, errAway.Error()), aw.err)
	}
	if s := err.Error(); !ja {
		if out, ok := enText[s]; ok {
			return out
		}
	}
	return err.Error()
}

// enText は、サーバー・コマンド・MCP が返す文の「日本語 → 英語」表。
var enText = map[string]string{
	// ---- 共通・場所・manifest ----
	"ホーム":          "Home",
	"PCのファイルを開く窓":  "Open your PC files from your phone",
	"見つかりません":      "Not found",
	"、":            ", ",

	// ---- アクセス制御 (access.go) ----
	"読み取り専用です":                                               "Read-only",
	"不明なホスト名です":                                              "Unknown host",
	"インターネットからは開けません":                                        "Not accessible from the internet",
	"他のサイトからは読み込めません":                                        "Not accessible from other sites",
	"この端末(%s)は許可されていません。PCの config.json の devices に追加してください。": "This device (%s) is not allowed. Add it to devices in config.json on your PC.",

	// ---- パス制限・ファイル読み取り (fence.go, server.go, sandbox.go, site.go, apk.go, keep.go, shot.go, thumb.go) ----
	"madoで見せる設定になっていない場所です":                           "This location isn't shared with mado",
	"鍵や認証情報の可能性があるため表示しません":                           "Hidden for safety because this may contain keys or credentials",
	"ファイルが見つかりません":                                    "File not found",
	"PC側で読み取りが許可されていません":                              "Permission denied on your PC",
	"PCでこのファイルを読めませんでした。少し待って、もう一度開いてください":            "Couldn't read this file on your PC. Wait a moment and try again",
	"アプリがまだありません。PCで make apk を実行してください":               "Android app not built yet. Run 'make apk' on your PC",
	"読み出す位置が正しくありません":                                  "Invalid byte offset",
	"検索語が長すぎます":                                       "Search query is too long",
	"リンクが無効です":                                        "Invalid link",
	"APKの形が想定と違います":                                   "Invalid APK format",
	"このページが残せる量(4MB)を超えました":                           "Page storage limit (4 MB) exceeded",
	"このページが残したものは、まだありません":                             "No data saved by this page yet",
	"絵を作る道具(ブラウザか ffmpeg)がPCにありません":                   "Preview tool (browser or ffmpeg) not found on this PC",
	"動画から絵を取り出せません: %w %s":                            "Couldn't extract video thumbnail: %w %s",
	"ビルド済みの %s を表示しています":                              "Showing built %s",
	"このHTMLはビルド前のもので、そのままではブラウザで動きません。PCで npm run build などを実行すると、できたページをここに表示します。": "This HTML needs a build before it can run in a browser. Run npm run build (or similar) on your PC and the built page will appear here.",

	// ---- 文書・Markdown (doc.go, markdown.go) ----
	"%d行のうち先頭%d行を表示しています":   "Showing first %[2]d of %[1]d rows",
	"表として読めないため、文字で表示しています": "Couldn't parse as a table. Showing as text.",
	"1行のJSONを整形して表示しています":  "Formatted single-line JSON",
	"メモ":                   "Note",
	"情報":                   "Info",
	"ヒント":                  "Tip",
	"重要":                   "Important",
	"注意":                   "Warning",
	"警告":                   "Caution",
	"プロパティ":                "Properties",

	// ---- 開発サーバー・命令実行 (servers.go, gate.go, run.go) ----
	"動いていません":                                              "Not running",
	"localhost:%d は動いていません":                                "localhost:%d is not running",
	"動いているサーバーを調べられません: %v":                               "Can't check running servers: %v",
	"同時に開ける開発サーバーは%dつまでです。使っていないものをPCで止めてください":            "You can open up to %d dev servers at once. Stop an unused one on your PC",
	"サーバーにつながりません":                                         "Can't reach server",
	"サーバーが止まっています":                                         "Server stopped",
	"PCで localhost:%d をもう一度動かすと、自動で開きます。":                 "Start localhost:%d again on your PC and it will open automatically.",
	"package.json に「%s」という命令はありません":                       "No script named \"%s\" in package.json",
	"止められませんでした。少し待って、もう一度試してください":                        "Couldn't stop the script. Please wait a moment and try again",
	"動かせませんでした。PCで同じ命令を試すと、理由が分かります":                      "Couldn't start the script. Run it on your PC to see why",

	// ---- AI 机・答え (desk.go) ----
	"この質問は、もうありません":                        "This question is no longer available",
	"届いた内容を読めませんでした。もう一度送ってください":          "Couldn't read request body. Please try again",
	"PCの中の mado コマンドだけが使えます":              "Only the mado command on this PC can access this endpoint",
	"「%s」への答え\n%s":                         "Reply to \"%s\"\n%s",
	"選んだもの: ":                              "Selected: ",
	"ことば: ":                                "Message: ",
	"ページから: ":                              "From page: ",

	// ---- CLI (main.go, agents.go, setup.go) ----
	"config.json と data を置くフォルダ(既定は bin の1つ上)": "Directory for config.json and data (default: parent of bin)",
	"[ファイル名](URL) の形で表示する":                     "Format output as [filename](URL)",
	`使い方:
  mado link <パス>…      スマホで開けるURLを表示する。main.go:42 のように行も指せる
  mado link http://localhost:5173/…  動いている開発サーバーを、スマホで開くURLを表示する
  mado link -m <パス>…   [ファイル名](URL) の形で表示する。チャットに貼るとき用
  mado agents            このPCのAIと、madoにつながっているかを表示する。on でつなぎ、off で外す
  mado mcp               AIのアプリから呼ばれ、標準入出力で道具を渡す(MCP)
  mado setup             このPCで使えるようにして、スマホで読み取るQRコードを出す
  mado serve             サーバーを動かす
  mado version           版を表示する`: `Usage:
  mado link <path>...                Print URLs you can open on your phone (supports main.go:42)
  mado link http://localhost:5173/... Print URL to open a running dev server on your phone
  mado link -m <path>...             Format as [filename](URL) for pasting into chat
  mado agents                        Show AI tools on this PC and connection status (on / off)
  mado mcp                           Run MCP server over stdio for AI apps
  mado setup                         Set up mado on this PC and show QR code for your phone
  mado serve                         Start the server
  mado version                       Print version`,
	"設定がJSONのオブジェクトではありません":                                                       "Config file is not a JSON object",
	"claude コマンドが見つかりません":                                                         "claude command not found",
	"mado agents の後には、on か off を書いてください":                                         "Use 'mado agents on' or 'mado agents off'",
	"つながっていません":                                                                  "not connected",
	"つながっています":                                                                   "connected",
	"\n新しく始める会話から使えます。":                                                           "\nAvailable in new conversations.",
	"\nmado agents on で、すべてのAIにつなぎます。ほかのAIには、MCPサーバーとして %s mcp を登録してください。\n": "\nRun 'mado agents on' to connect all detected AI tools. For other tools, register '%s mcp' as an MCP server.\n",
	"1件を書き換えられませんでした":                                                            "Failed to update 1 config",
	"%d件を書き換えられませんでした":                                                           "Failed to update %d configs",
	"Tailscaleが入っていません。https://tailscale.com/download から入れて、もう一度実行してください":     "Tailscale is not installed. Install it from https://tailscale.com/download and try again",
	"Tailscaleが動いていません。sudo systemctl enable --now tailscaled のあと、もう一度実行してください (%w)": "Tailscale is not running. Run 'sudo systemctl enable --now tailscaled' and try again (%w)",
	"Tailscaleにログインしていません。sudo tailscale up のあと、もう一度実行してください":                 "Not signed in to Tailscale. Run 'sudo tailscale up' and try again",
	"HTTPSが無効です。https://login.tailscale.com/admin/dns の下にある Enable HTTPS を押し、もう一度実行してください": "HTTPS is disabled. Click 'Enable HTTPS' at the bottom of https://login.tailscale.com/admin/dns and try again",
	"Tailscaleにつながっています":                                                         "Connected to Tailscale",
	"サーバーが動いています(PCにログインすると自動で始まります)":                                           "Server is running (starts automatically when you log in)",
	"自分のスマホだけに公開しました":                                                            "Published to your phone only",
	"- つなげなかったAIがあります。直してから mado agents on を実行してください\n%s":                        "- Some AI tools could not be connected. Fix the issue and run 'mado agents on'\n%s",
	"AIから使えます(外すときは mado agents off)":                                             "Ready for AI tools (run 'mado agents off' to disconnect)",
	"\nスマホのTailscaleをオンにして、これを読み取ってください。\n\n%s\n  https://%s\n\n":                 "\nTurn on Tailscale on your phone and scan this QR code.\n\n%s\n  https://%s\n\n",
	"開いた画面の「アプリを入れる」から、Androidアプリも入れられます。":                                       "You can also install the Android app from 'Install app' on the page.",
	"ブラウザのまま使えます。Androidアプリを作るときは make apk を実行します。":                                "You can use it in your browser. Run 'make apk' to build the Android app.",
	"サーバーが応答しません。journalctl --user -u mado -n 20 で理由を確かめてください":                  "Server is not responding. Run 'journalctl --user -u mado -n 20' to see why",
	"ポート%dは別の用途 (%s) で使っています。config.json の %s を変えて、もう一度実行してください":             "Port %d is already in use (%s). Change '%s' in config.json and try again",
	"公開する許可がありません。sudo tailscale set --operator=$USER のあと、もう一度実行してください":        "Permission denied to publish. Run 'sudo tailscale set --operator=$USER' and try again",
	"- %s がすでにあるので、mado コマンドは置きませんでした。%s を使ってください\n":                           "- %s already exists, so the mado symlink was skipped. Use %s\n",

	// ---- MCP (mcp.go) ----
	guide: `The user views PC files and replies to AI questions on their phone via mado, and may be away from the PC.
- Paste mado_link output verbatim when mentioning PC files or dev servers. Never build URLs yourself.
- Use mado_ask to compare options or ask questions when the user may be away.
- Use mado_show when finishing work taking 10+ min or when something is ready to review. Skip for short tasks.
- Use mado_read for late replies and data the user entered in HTML pages.`,
	pageGuide: ` HTML files open directly without a server and run scripts. Design for 390px width, set viewport, and avoid inner vertical scroll containers. Keep images, CSS, and scripts in the same project with relative paths. Values written to localStorage persist on the PC and are readable via mado_read. To send a reply from a button, call await window.mado?.send(value).`,
	"ファイルかフォルダの絶対パス":                                                       "Absolute paths to files or folders",
	"スマホで答えてもらう":                                                           "Ask on phone",
	"質問を利用者のスマートフォンに出し、答えが届くまで待って返す。path を付けた案は、見本の絵が付き、開いて見比べてから選べる。利用者は言葉も添えられる。1回に聞くことは1つにし、案は3つ前後にする。": "Show a question on the user's phone and wait for a reply. Options with a path include previews so the user can inspect and compare them. The user can also add text. Ask one question at a time with around 3 options.",
	"聞きたいこと。1文で書く":                                                         "Question to ask, in one sentence",
	"選択肢。言葉だけで答えてもらうときは省く":                                                "Choices. Omit for a free-text reply",
	"選択肢の名前":                                                                "Option label",
	"その案のファイルの絶対パス。言葉だけの選択肢では省く":                                          "Absolute path to the option's file. Omit for text-only options",
	"いくつも選べるようにする":                                                         "Allow selecting multiple options",
	"スマホに知らせる":                                                             "Notify phone",
	"利用者のスマートフォンに、ひとことと、できたファイルを知らせる。答えは待たない。":                         "Send a short note and finished files to the user's phone without waiting for a reply.",
	"何ができたか、何が終わったか。1文で書く":                                               "What is ready or finished, in one sentence",
	"スマホで開けるリンク":                                                           "Phone link",
	"PCのファイル、フォルダ、動いている開発サーバーの画面を、利用者がスマートフォンで開けるリンクにする。返答には、出力をそのまま貼る。": "Turn PC files, folders, or running dev servers into links the user can open on their phone. Paste the output verbatim in your reply.",
	"絶対パス。/a/main.go:42 のように行も指せる。開発サーバーは http://localhost:5173/cart のように書く": "Absolute paths (e.g. /a/main.go:42 for a line) or dev server URLs (e.g. http://localhost:5173/cart)",
	"届いた答えを読む":                                                             "Read replies",
	"mado_ask が待つのをやめた後に届いた答えと、HTMLに利用者が入力した内容を読む。どちらも省くと、まだ読んでいない答えをすべて返す。": "Read replies that arrived after mado_ask timed out, or data the user entered in HTML pages. Omit both parameters to return all unread replies.",
	"mado_ask が返した番号。答えが届くまで、続けて待つ":                                        "ID returned by mado_ask. Keeps waiting until a reply arrives",
	"HTMLの絶対パス。localStorage と mado.send で残した内容を返す":                        "Absolute path to an HTML file. Returns data saved via localStorage and mado.send",
	"AIの名前。省くと、相手が名乗った名前を使う":                                            "AI name (defaults to client name)",
	"答えを待つ秒数":                                                               "Seconds to wait for a reply",
	"ない命令です: ":                                                              "Unknown method: ",
	"ない道具です: ":                                                              "Unknown tool: ",
	"スマホの答えを待っています":                                                        "Waiting for reply from phone",
	"\n\n前の質問への答えが、スマホから届いている。\n":                                          "\n\nA reply to an earlier question arrived from the phone:\n",
	"question に、聞きたいことを書いてください":                                            "Provide a question in 'question'",
	"できました":                                                                 "Done",
	"スマホに知らせた。":                                                            "Notified phone.",
	"スマホに知らせた。返答には、次のリンクを貼る。\n":                                           "Notified phone. Paste these links in your reply:\n",
	"paths に、絶対パスか http://localhost のURLを書いてください":                            "Provide absolute paths or http://localhost URLs in 'paths'",
	"\n\n開けないもの\n":                                                           "\n\nUnavailable:\n",
	"まだ読んでいない答えはない。":                                                        "No unread replies.",
	"まだ答えがない(番号 %s)。進められる作業があれば先に進め、mado_read にこの番号を渡して続けて待つ。待たずに返答を終えるなら、スマホで答えた後に、この会話へひとこと送ってもらうよう利用者に伝える。": "No reply yet (ID %s). Continue any independent work if possible, then call mado_read with this ID to keep waiting. If you finish your response without waiting, ask the user to send a quick message here after replying on their phone.",
	"mado setup がまだ済んでいません: %w":                                              "mado setup hasn't been run yet: %w",
	"mado が動いていません。systemctl --user status mado の結果を利用者に伝えてください":          "mado is not running. Share the output of 'systemctl --user status mado' with the user",
}
