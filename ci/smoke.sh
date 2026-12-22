#!/bin/bash
# macOSとWindowsで、配布物の導入から、閲覧・開発サーバー・更新・撤去までを通す。GitHub Actions が、使い捨てのPCで実行する。
# 利用者の設定を書き換えるので、手元のPCでは実行しない。
set -euo pipefail
[ "${CI:-}" = true ] || { echo "使い捨ての環境でだけ実行します" >&2; exit 1; }
cd "$(dirname "$0")/.."
export LC_ALL=en_US.UTF-8
win=; exe=
case "$(uname -s)" in MINGW* | MSYS*) win=1 exe=.exe ;; esac
arch=$(go env GOARCH)
ok() { echo "ok   $*"; }
die() { echo "FAIL $*" >&2; echo "--- mado.log" >&2; cat "$dir/data/mado.log" >&2 || true; exit 1; }
code() { curl -s -o /dev/null -w '%{http_code}' "$@"; }

if [ $win ]; then
  home=$(cygpath -m "$USERPROFILE") dir=$(cygpath -u "$LOCALAPPDATA")/mado
  mkdir -p "/c/Program Files/Tailscale"; go build -o "/c/Program Files/Tailscale/tailscale.exe" ./ci/tailscale
  script="Get-Content -Raw -Encoding UTF8 docs/install.ps1"
  [ -d dist/release ] || script="irm https://iiinno.github.io/mado/install.ps1"
  shell=powershell; install() { $shell -NoProfile -ExecutionPolicy Bypass -Command "$script | iex"; shell=pwsh; } # 2回目は新しいPowerShellで
else
  home=$HOME dir=$HOME/.local/share/mado
  sudo mkdir -p /usr/local/bin; go build -o /tmp/tailscale ./ci/tailscale; sudo mv /tmp/tailscale /usr/local/bin/
  install() { if [ -d dist/release ]; then sh docs/install.sh; else curl -fsSL https://iiinno.github.io/mado/install.sh | sh; fi; }
fi
url=http://127.0.0.1:4600 mado=$dir/bin/mado$exe
enc() { node -p 'encodeURIComponent(process.argv[1])' "$1"; }
doc() { echo "$url/api/doc?p=$(enc "$1")"; }

has() { local got; got=$(curl -s "$1"); [[ $got == *"$2"* ]] || { echo "$got" | cut -c1-600; return 1; }; }

app="$home/Projects/試し がぎ"
mkdir -p "$app/src" "$home/.codex" "$home/Projects/site"
echo '# 見出し' > "$app/README.md"; echo 'package main' > "$app/src/main.go"; echo KEY=1 > "$app/.env"
echo '<!doctype html><title>x</title><body style="background:#c00"><h1>hi</h1>' > "$home/Projects/site/index.html"
echo '{"scripts":{"dev":"node s.js"}}' > "$app/package.json"
echo 'require("http").createServer((q,r)=>{r.setHeader("content-type","text/html");r.end("<title>demo</title>")}).listen(5173,"127.0.0.1")' > "$app/s.js"

if [ -d dist/release ]; then # なければ、公開した最新の版を入れる
  (cd dist/release && python3 -m http.server 4999 --bind 127.0.0.1 >/dev/null 2>&1) & web=$!
  trap 'kill $web 2>/dev/null || true' EXIT
  sleep 2; export MADO_FROM=http://127.0.0.1:4999
fi
install || die "導入"
"$mado" version; ok "導入"

[ "$(code $url/)" = 200 ] || die "画面"
[ "$(code "$(doc "$app/README.md")")" = 200 ] || die "日本語のフォルダ"
for p in "$app/.env" "$app/.ENV" "$home/.codex/config.toml" "$home/Library/LaunchAgents/jp.mado.plist" "$home/library/LaunchAgents/jp.mado.plist" "$home/AppData/Local/mado/data/key" "$home/APPDATA/Local/mado/data/key" "$home/.local/share/mado/data/key"; do
  c=$(code "$(doc "$p")"); [ "$c" = 403 ] || [ "$c" = 404 ] || die "見えてはいけないもの ($c): $p"
done
[ "$(code -H 'X-Forwarded-For: 100.64.0.2' $url/)" = 200 ] || die "自分のスマホ"
[ "$(code -H 'X-Forwarded-For: 100.64.0.3' $url/)" = 403 ] || die "ほかの人のスマホ"
ok "見せる範囲"

has "$url/api/search?q=$(enc がぎ)" 試し || die "検索"
link=$(cd "$app" && "$mado" link -m src/main.go:1 README.md) || die "link"; echo "$link"
raw=$(echo "$link" | sed -n 's/.*(https:\/\/[^/]*\(.*\))$/\1/p' | tail -1)
[ "$(code "$url$raw")" = 200 ] || die "リンク先 $raw"
ok "検索とリンク"

"$mado" link http://localhost:5173/ 2>/dev/null && die "動いていないサーバーのリンク"
# Git Bash は、引数の日本語を別の文字コードに変えるので、標準入力で渡す
run() { printf '{"Dir":"%s","Name":"dev","Stop":%s}' "$app" "$1" | curl -s -X POST -H 'X-Mado: 1' -H 'Content-Type: application/json' --data-binary @- $url/api/run; echo; }
run false
state="$url/api/run?dir=$(enc "$app")&name=dev"
for _ in $(seq 40); do has "$state" '"port":5173' >/dev/null && break; sleep 1; done
has "$state" '"port":5173' || die "開発サーバーを見つける"
"$mado" link http://localhost:5173/ || die "開発サーバーのリンク"
has "$(doc "$app")" '"title":"demo"' >/dev/null || { sleep 3; has "$(doc "$app")" '"title":"demo"'; } || die "フォルダの画面"
run true; [ "$(code http://127.0.0.1:5173/)" = 000 ] || die "止める"
ok "開発サーバー"

[ "$(code "$url/thumb?p=$(enc "$home/Projects/site/index.html")")" = 200 ] || die "HTMLの見本の絵"
ok "HTMLの見本の絵"

grep -q mcp_servers.mado "$home/.codex/config.toml" || die "AIへの登録"
sleep 1000 | "$mado" mcp & mcp=$!
sleep 1; install || die "動いている間の更新"
[ "$(code $url/)" = 200 ] || die "更新の後"
kill $mcp 2>/dev/null || true
ok "更新"

"$mado" remove || die "撤去"
sleep 3; [ "$(code $url/)" = 000 ] || die "撤去の後も動いている"
grep -q mado "$home/.codex/config.toml" && die "AIへの登録が残っている"
ok "撤去"
