#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
out=$(realpath -m "${1:?Pass an empty output directory}")
mkdir "$out"
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
root=$tmp/zapret-go
mkdir -p "$root"/{bin,scripts,lists}
cp LICENSE.txt config.default.env "$root/"
cp -r profiles lua "$root/"
cp bin/*.bin "$root/bin/"
cp lists/{ipset-default,ipset-exclude,list-exclude,list-general,list-google}.txt "$root/lists/"
cp scripts/targets.txt "$root/scripts/"
for list in list-general list-exclude ipset-exclude; do touch "$root/lists/$list-user.txt"; done
cp "$root/lists/ipset-default.txt" "$root/lists/ipset-all.txt"
cp zapret.cmd zapret-go.bat install.ps1 "$root/"
cp scripts/autostart.ps1 "$root/scripts/"
curl -q -fsSL --proto '=https' --retry 2 -o "$root/LICENSE-Windows.txt" \
  https://raw.githubusercontent.com/basil00/WinDivert/v2.2.2/LICENSE
(cd "$root" && echo '14a0cb5214d536e4fdae6aa3f5696f981eeda106cd026e9794bba489ee79d628  LICENSE-Windows.txt' | sha256sum -c -)
# Use the same pinned revision and checksums as the Windows repair installer.
revision=$(awk -F"'" '/^\$revision = / {print $2}' install.ps1)
[[ $revision =~ ^[0-9a-f]{40}$ ]]
runtime=(winws2.exe cygwin1.dll WinDivert.dll WinDivert64.sys)
for name in "${runtime[@]}"; do
  hash=$(awk -F"'" -v name="$name" '$2 == name {print $4}' install.ps1)
  [[ $hash =~ ^[0-9a-f]{64}$ ]]
  curl -q -fsSL --proto '=https' --retry 2 -o "$root/bin/$name" \
    "https://raw.githubusercontent.com/Flowseal/zapret-discord-youtube/$revision/bin/$name"
  (cd "$root/bin" && echo "$hash  $name" | sha256sum -c -)
done
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go -C tui build -buildvcs=false -trimpath -o "$root/bin/zapret-tui.exe" .
(cd "$tmp" && bsdtar --format zip -cf "$out/zapret-go-windows-x64.zip" zapret-go)
for name in "${runtime[@]}"; do rm "$root/bin/$name"; done
rm "$root"/{LICENSE-Windows.txt,zapret.cmd,zapret-go.bat,install.ps1,scripts/autostart.ps1,bin/zapret-tui.exe}
cp zapret.sh "$root/"
cp scripts/{daemon,autostart,diag,firewall,lib,update}.sh "$root/scripts/"
cp -r .service "$root/"
cp bin/nfqws2 "$root/bin/"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C tui build -buildvcs=false -trimpath -o "$root/bin/zapret-tui" .
"$root/zapret.sh" check all
rm -rf "$root/.state"
tar -C "$tmp" -czf "$out/zapret-go-linux-x64.tar.gz" zapret-go
(cd "$out" && sha256sum *.tar.gz *.zip > SHA256SUMS)
