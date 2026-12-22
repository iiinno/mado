#!/bin/sh
# 配布物に入る部品のライセンスを THIRD_PARTY.md に集める。部品を足したり上げたりしたら実行する
set -eu
out=$PWD/THIRD_PARTY.md
tmp=$(mktemp -d)
gather() { (cd "$1" && go run github.com/google/go-licenses@v1.6.0 save . --save_path "$tmp/$2" --ignore mado 2>/dev/null) || test -d "$tmp/$2"; }
gather . server
gather android/core app
{
  echo "# Third-party licenses"
  echo
  echo "mado includes the following software. PDF.js, KaTeX and Mermaid are in web/vendor with their own LICENSE files; PDF.js and AndroidX WebKit (in the Android app) are under the Apache License 2.0, reproduced below for klauspost/compress."
  for part in server app; do
    (cd "$tmp/$part" && find . -type f | sort) | while read -r f; do
      printf '\n## %s\n\n(%s)\n\n```text\n' "$(dirname "${f#./}")" "$([ $part = server ] && echo "PC server" || echo "Android app")"
      cat "$tmp/$part/$f"
      printf '\n```\n'
    done
  done
} > "$out"
wc -c "$out"
