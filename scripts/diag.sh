#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091
source "$SCRIPT_DIR/lib.sh"

ok()   { printf '[ OK ] '; say "$@"; }
bad()  { printf '[FAIL] '; say "$@"; }
warn() { printf '[WARN] '; say "$@"; }
info() { printf '[INFO] '; say "$@"; }

load_config

say "== zapret-linux diagnostics ==" "== Диагностика zapret-linux =="
say "root: $ROOT_DIR" "Каталог: $ROOT_DIR"
echo

# nfqws2 presence
if nfq="$(find_nfqws2 2>/dev/null)"; then
  ok "nfqws2 found: $nfq" "Найден nfqws2: $nfq"
  if "$nfq" --version >/dev/null 2>&1; then
    ok "nfqws2 executes" "nfqws2 запускается"
  else
    bad "nfqws2 cannot execute; check shared libraries" "Не удалось запустить nfqws2. Проверьте библиотеки"
  fi
else
  bad "nfqws2 not found. Build it (see README) or set NFQWS2_BIN in config.env." "nfqws2 не найден. Соберите его (см. README) или задайте NFQWS2_BIN в config.env."
fi

# firewall tools
if command -v nft >/dev/null 2>&1; then
  ok "nftables installed: $(command -v nft)" "Установлен nftables: $(command -v nft)"
else
  warn "nft not found" "nft не найден"
fi
if command -v iptables >/dev/null 2>&1; then
  ok "iptables installed: $(command -v iptables)" "Установлен iptables: $(command -v iptables)"
else
  warn "iptables not found" "iptables не найден"
fi

# process
if is_running; then
  ok "nfqws2 is running (pid $(current_pid))" "nfqws2 работает (PID $(current_pid))"
else
  warn "nfqws2 is not running" "nfqws2 не запущен"
fi

# firewall rules
fw="$(detect_fwtype 2>/dev/null || echo unknown)"
info "detected fwtype: $fw (configured: $FWTYPE)" "Сетевой экран: $fw (в настройках: $FWTYPE)"
if (( EUID != 0 )); then
  info "Rule inspection requires sudo" "Для проверки правил нужен sudo"
elif [[ "$fw" == "nftables" ]]; then
  if nft list table inet zapret_linux >/dev/null 2>&1; then
    ok "nftables table inet zapret_linux present" "Найдена таблица nftables inet zapret_linux"
  else
    warn "nftables table inet zapret_linux not present (service not applied?)" "Нет таблицы nftables inet zapret_linux (служба не запущена?)"
  fi
elif [[ "$fw" == "iptables" ]]; then
  if iptables -t mangle -S ZAPRET_LINUX 2>/dev/null | grep -q "NFQUEUE --queue-num $QNUM"; then
    ok "iptables mangle rule for queue $QNUM present" "Найдено правило iptables mangle для очереди $QNUM"
  else
    warn "iptables mangle rule for queue $QNUM not present" "Нет правила iptables mangle для очереди $QNUM"
  fi
fi

# lists
for f in list-general.txt list-google.txt ipset-all.txt list-exclude.txt; do
  if [[ -s "$ROOT_DIR/lists/$f" ]]; then
    lines=$(wc -l < "$ROOT_DIR/lists/$f")
    ok "list present: lists/$f ($lines lines)" "Найден список: lists/$f (строк: $lines)"
  else
    warn "list missing/empty: lists/$f" "Список пуст или отсутствует: lists/$f"
  fi
done

# lua/blobs
if [[ -f "$ROOT_DIR/lua/blobs.lua" ]]; then ok "lua/blobs.lua present" "Найден lua/blobs.lua"; else bad "lua/blobs.lua missing" "Не найден lua/blobs.lua"; fi
bin_count=$(ls -1 "$ROOT_DIR/bin"/*.bin 2>/dev/null | wc -l | tr -d ' ')
info "bin blobs: $bin_count files" "Файлов данных в bin: $bin_count"

# config
info "strategy=$STRATEGY game_filter=$GAME_FILTER_MODE ipset=$IPSET_MODE youtube_ws=$YOUTUBE_WS_MODE qnum=$QNUM"

# DNS check (basic)
if command -v getent >/dev/null 2>&1; then
  if getent hosts discord.com >/dev/null 2>&1; then
    ok "DNS resolves discord.com" "DNS определяет адрес discord.com"
  else
    warn "DNS cannot resolve discord.com (check system DNS/DoH)" "Не удалось определить адрес discord.com (проверьте системный DNS/DoH)"
  fi
fi

# conflicting services
for svc in zapret.service zapret2.service goodbyeDPI.service; do
  if systemctl is-active --quiet "$svc" 2>/dev/null; then
    warn "conflicting service active: $svc" "Обнаружен конфликт со службой: $svc"
  fi
done

echo
say "Tip: run 'sudo ./zapret.sh status' and 'sudo ./zapret.sh firewall status' for more." "Подробнее: 'sudo ./zapret.sh status' и 'sudo ./zapret.sh firewall status'."
