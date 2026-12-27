#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
out=$(realpath -m "${1:?Pass an empty output directory}")
mkdir "$out"
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
root=$tmp/zapret-go
mkdir -p "$root"/{bin,scripts,lists}
cp LICENSE.txt THIRD_PARTY_NOTICES.txt config.default.env "$root/"
cp -r profiles lua "$root/"
cp bin/*.bin "$root/bin/"
cp lists/{ipset-default,ipset-exclude,list-exclude,list-general,list-google}.txt "$root/lists/"
cp scripts/targets.txt "$root/scripts/"
cp zapret.cmd zapret-go.bat install.ps1 "$root/"
cp scripts/autostart.ps1 "$root/scripts/"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go -C tui build -buildvcs=false -trimpath -o "$root/bin/zapret-tui.exe" .
(cd "$tmp" && bsdtar --format zip -cf "$out/zapret-go-windows-x64.zip" zapret-go)
rm "$root"/{zapret.cmd,zapret-go.bat,install.ps1,scripts/autostart.ps1,bin/zapret-tui.exe}
cp zapret.sh "$root/"
cp scripts/{daemon,autostart,diag,firewall,lib,update}.sh "$root/scripts/"
cp -r .service "$root/"
cp bin/nfqws2 "$root/bin/"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C tui build -buildvcs=false -trimpath -o "$root/bin/zapret-tui" .
for list in list-general list-exclude ipset-exclude; do touch "$root/lists/$list-user.txt"; done
cp "$root/lists/ipset-default.txt" "$root/lists/ipset-all.txt"
"$root/zapret.sh" check all
rm -rf "$root/.state"
tar -C "$tmp" -czf "$out/zapret-go-linux-x64.tar.gz" zapret-go
(cd "$out" && sha256sum *.tar.gz *.zip > SHA256SUMS)
