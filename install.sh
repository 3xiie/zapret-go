#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")"
[[ $(uname -s) == Linux ]] || { echo 'This version requires Linux.' >&2; exit 1; }
for tool in git go make cc pkg-config python3 flock curl ping; do
  command -v "$tool" >/dev/null || { echo "Missing dependency: $tool (see README.md)" >&2; exit 1; }
done
command -v nft >/dev/null || command -v iptables >/dev/null || { echo 'Install nftables or iptables.' >&2; exit 1; }
exec 9<.
flock -n 9 || { echo 'Another operation is in progress.' >&2; exit 1; }
if [[ -e .state/nfqws2.pid || -e .state/pre-test.env || -e .state/pre-test.stopped ]]; then
  echo 'Stop the local service or recover an interrupted test before installing.' >&2
  exit 1
fi

rev=83e0350d7552bffa07f9feb0c06ced6222868a95
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
go -C tui build -trimpath -o "$tmp/zapret-tui" .
git init -q "$tmp/engine"
git -C "$tmp/engine" fetch --depth=1 https://github.com/bol-van/zapret2.git "$rev"
git -C "$tmp/engine" checkout -q --detach "$rev"
make -C "$tmp/engine/nfq2"
install -m755 "$tmp/engine/nfq2/nfqws2" "$tmp/zapret-tui" bin/
for name in list-general list-exclude ipset-exclude; do
  file="lists/$name-user.txt"
  [[ -e $file ]] || touch "$file"
done
[[ -e lists/ipset-all.txt ]] || cp lists/ipset-default.txt lists/ipset-all.txt
./zapret.sh check all
echo 'Ready. Run ./zapret.sh to open the terminal interface.'
