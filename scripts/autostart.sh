#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
(( EUID == 0 )) || exec sudo -- bash ./scripts/autostart.sh

dest=/opt/zapret-linux
unit=/etc/systemd/system/zapret-linux.service
[[ -d /run/systemd/system ]] || { echo 'systemd is required' >&2; exit 1; }
if [[ -e $dest || -L $dest || -e $unit || -L $unit ]]; then
  echo 'Existing installation detected. Check: systemctl status zapret-linux' >&2
  exit 1
fi
if systemctl is-active --quiet zapret.service || systemctl is-enabled --quiet zapret.service; then
  echo 'Disable the other zapret.service first.' >&2
  exit 1
fi

umask 022
mkdir -m 755 "$dest"
trap 'rm -rf -- "$dest"' EXIT
install -d "$dest"/{bin,lists,lua,profiles,scripts}
install -m 755 zapret.sh "$dest/"
install -m 755 scripts/{lib,daemon,firewall}.sh "$dest/scripts/"
install -m 755 bin/nfqws2 "$dest/bin/"
install -m 644 bin/*.bin "$dest/bin/"
if [[ -f bin/libnetfilter_queue.so.1 ]]; then
  install -m 644 bin/libnetfilter_queue.so.1 "$dest/bin/"
fi
install -m 644 lists/*.txt "$dest/lists/"
install -m 644 lua/*.lua "$dest/lua/"
install -m 644 profiles/*.conf "$dest/profiles/"
install -m 644 config.default.env "$dest/"
if [[ -f config.env ]]; then install -m 600 config.env "$dest/"; fi
"$dest/zapret.sh" check
install -m 644 .service/zapret-linux.service "$unit"
trap - EXIT
systemctl daemon-reload
systemctl enable zapret-linux.service
systemctl is-enabled zapret-linux.service
