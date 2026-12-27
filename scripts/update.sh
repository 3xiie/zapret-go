#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091
source "$SCRIPT_DIR/lib.sh"
lock_project

IPSET_URL="${IPSET_URL:-https://raw.githubusercontent.com/Flowseal/zapret-discord-youtube/refs/heads/main/.service/ipset-service.txt}"
HOSTS_URL="${HOSTS_URL:-https://raw.githubusercontent.com/Flowseal/zapret-discord-youtube/refs/heads/main/.service/hosts}"

fetch() {
  local url="$1" out="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fL --retry 3 --connect-timeout 10 -o "$out" "$url"
  elif command -v wget >/dev/null 2>&1; then
    wget -O "$out" "$url"
  else
    die "curl or wget is required" "Требуется curl или wget"
  fi
}

cmd_ipset() {
  load_config
  local target="$ROOT_DIR/lists/ipset-all.txt"
  local tmp="$target.tmp.$$"
  log "Downloading ipset-all.txt ..." "Скачивание ipset-all.txt…"
  fetch "$IPSET_URL" "$tmp"
  if [[ ! -s "$tmp" ]]; then
    rm -f "$tmp"
    die "Downloaded ipset is empty" "Загруженный IPSet пуст"
  fi
  if ! python3 - "$tmp" <<'PY'
import ipaddress
import sys

for number, raw in enumerate(open(sys.argv[1], encoding="ascii"), 1):
    value = raw.split("#", 1)[0].strip()
    if not value:
        continue
    try:
        ipaddress.ip_network(value, strict=False)
    except ValueError:
        raise SystemExit(f"invalid IPSet line {number}")
PY
  then
    rm -f "$tmp"
    die "Downloaded ipset has an invalid line" "Загруженный IPSet содержит неверную строку"
  fi
  mv "$tmp" "$target"
  log "Updated: $target ($(wc -l < "$target") lines)" "Обновлено: $target (строк: $(wc -l < "$target"))"
}

cmd_hosts() {
  load_config
  local tmp="$STATE_DIR/hosts.remote.$$"
  log "Downloading hosts ..." "Скачивание hosts…"
  fetch "$HOSTS_URL" "$tmp"
  echo
  say "Downloaded hosts saved to: $tmp" "Файл hosts сохранён: $tmp"
  say "Review it and merge into /etc/hosts manually if you need it." "Проверьте файл и при необходимости вручную внесите изменения в /etc/hosts."
  say "The original Windows script does the same (manual merge)." "Исходный скрипт Windows также предполагает ручное объединение."
}

cmd_self() {
  if command -v git >/dev/null 2>&1 && [[ -d "$ROOT_DIR/.git" ]]; then
    log "Updating repo via git pull..."
    (cd "$ROOT_DIR" && git pull --ff-only)
  else
    log "This is not a git checkout. Update manually (download a new release/archive)."
  fi
}

case "${1:-}" in
  ipset) cmd_ipset ;;
  hosts) cmd_hosts ;;
  self)  cmd_self ;;
  *)
    echo "Usage: $0 {ipset|hosts|self}" >&2
    exit 2
    ;;
esac
