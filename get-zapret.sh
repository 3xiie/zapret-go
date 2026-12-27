#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $(uname -sm) == 'Linux x86_64' ]] || { echo 'Requires Linux x86_64.' >&2; exit 1; }
for tool in curl tar gzip sha256sum python3 flock ping awk; do
  command -v "$tool" >/dev/null || { echo "Install $tool first." >&2; exit 1; }
done
command -v nft >/dev/null || command -v iptables >/dev/null || { echo 'Install nftables or iptables.' >&2; exit 1; }
dest=$PWD/zapret-go
[[ ! -e $dest && ! -L $dest ]] || { echo 'zapret-go already exists. Choose an empty parent directory.' >&2; exit 1; }
tmp=$(mktemp -d "$PWD/.zapret-install.XXXXXXXX")
trap 'rm -rf -- "$tmp"' EXIT
cd "$tmp"
url=https://github.com/3xiie/zapret-go/releases/download/v0.1.0/zapret-go-linux-x64.tar.gz
curl -q -fsSL --proto '=https' --retry 2 -o linux.tar.gz "$url"
echo '979ff4430933eef1193832aa0b98397f74e6620fe32bf192fa518a4a7caedc18  linux.tar.gz' | sha256sum -c -
tar -xzf linux.tar.gz
test -x ./zapret-go/bin/zapret-tui
./zapret-go/zapret.sh check all
mv -Tn zapret-go "$dest"
[[ ! -d zapret-go ]] || { echo 'Destination already exists.' >&2; exit 1; }
echo 'Ready. Run ./zapret-go/zapret.sh'
