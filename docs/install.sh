#!/bin/sh
# mado を入れて、使えるようにする。もう一度実行すると、新しい版に替わる。設定 (config.json) と data は残る
# Installs mado, or updates it. Your config.json and data are kept.
set -eu
case "$(uname -s)-$(uname -m)" in
  Linux-x86_64) arch=amd64 ;;
  Linux-aarch64 | Linux-arm64) arch=arm64 ;;
  *) echo "mado は Linux (x86_64 / arm64) で動きます。 / mado runs on Linux (x86_64 / arm64)." >&2; exit 1 ;;
esac
from=${MADO_FROM:-https://github.com/iiinno/mado/releases/latest/download}
dir=${MADO_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/mado}
file=mado-linux-$arch.tar.gz
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fL --progress-bar -o "$tmp/$file" "$from/$file"
curl -fsSL -o "$tmp/SHA256SUMS" "$from/SHA256SUMS"
(cd "$tmp" && sha256sum --check --ignore-missing --quiet SHA256SUMS)
mkdir -p "$dir"
tar -xzf "$tmp/$file" -C "$dir" --strip-components=1
"$dir/bin/mado" setup
