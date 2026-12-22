#!/bin/sh
# mado を入れて、使えるようにする。もう一度実行すると、新しい版に替わる。設定 (config.json) と data は残る
# Installs mado, or updates it. Your config.json and data are kept.
set -eu
case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) os= ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) os= ;;
esac
if [ -z "$os" ]; then
  echo "このOSには対応していません。Windowsでは PowerShell で irm https://iiinno.github.io/mado/install.ps1 | iex を実行してください。" >&2
  echo "This system is not supported. On Windows, run this in PowerShell: irm https://iiinno.github.io/mado/install.ps1 | iex" >&2
  exit 1
fi
from=${MADO_FROM:-https://github.com/iiinno/mado/releases/latest/download}
dir=${MADO_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/mado}
file=mado-$os-$arch.tar.gz
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fL --progress-bar -o "$tmp/$file" "$from/$file"
curl -fsSL -o "$tmp/SHA256SUMS" "$from/SHA256SUMS"
sum=sha256sum
command -v sha256sum >/dev/null || sum="shasum -a 256"
(cd "$tmp" && grep " $file\$" SHA256SUMS | $sum -c - >/dev/null)
mkdir -p "$dir"
tar -xzf "$tmp/$file" -C "$dir" --strip-components=1
"$dir/bin/mado" setup
