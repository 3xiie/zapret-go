#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091
source "$SCRIPT_DIR/lib.sh"

ok()   { printf '[ OK ] %s\n' "$*"; }
bad()  { printf '[FAIL] %s\n' "$*"; }
warn() { printf '[WARN] %s\n' "$*"; }
info() { printf '[INFO] %s\n' "$*"; }

load_config

echo "== zapret-linux diagnostics =="
echo "root: $ROOT_DIR"
echo

# nfqws2 presence
if nfq="$(find_nfqws2 2>/dev/null)"; then
  ok "nfqws2 found: $nfq"
  if "$nfq" --version >/dev/null 2>&1; then
    ok "nfqws2 executes"
  else
    bad "nfqws2 cannot execute; check shared libraries"
  fi
else
  bad "nfqws2 not found. Build it (see README) or set NFQWS2_BIN in config.env."
fi

# firewall tools
if command -v nft >/dev/null 2>&1; then
  ok "nftables installed: $(command -v nft)"
else
  warn "nft not found"
fi
if command -v iptables >/dev/null 2>&1; then
  ok "iptables installed: $(command -v iptables)"
else
  warn "iptables not found"
fi

# process
if is_running; then
  ok "nfqws2 is running (pid $(current_pid))"
else
  warn "nfqws2 is not running"
fi

# firewall rules
fw="$(detect_fwtype 2>/dev/null || echo unknown)"
info "detected fwtype: $fw (configured: $FWTYPE)"
if (( EUID != 0 )); then
  info "Rule inspection requires sudo"
elif [[ "$fw" == "nftables" ]]; then
  if nft list table inet zapret_linux >/dev/null 2>&1; then
    ok "nftables table inet zapret_linux present"
  else
    warn "nftables table inet zapret_linux not present (service not applied?)"
  fi
elif [[ "$fw" == "iptables" ]]; then
  if iptables -t mangle -S ZAPRET_LINUX 2>/dev/null | grep -q "NFQUEUE --queue-num $QNUM"; then
    ok "iptables mangle rule for queue $QNUM present"
  else
    warn "iptables mangle rule for queue $QNUM not present"
  fi
fi

# lists
for f in list-general.txt list-google.txt ipset-all.txt list-exclude.txt; do
  if [[ -s "$ROOT_DIR/lists/$f" ]]; then
    ok "list present: lists/$f ($(wc -l < "$ROOT_DIR/lists/$f") lines)"
  else
    warn "list missing/empty: lists/$f"
  fi
done

# lua/blobs
if [[ -f "$ROOT_DIR/lua/blobs.lua" ]]; then ok "lua/blobs.lua present"; else bad "lua/blobs.lua missing"; fi
bin_count=$(ls -1 "$ROOT_DIR/bin"/*.bin 2>/dev/null | wc -l | tr -d ' ')
info "bin blobs: $bin_count files"

# config
info "strategy=$STRATEGY game_filter=$GAME_FILTER_MODE ipset=$IPSET_MODE youtube_ws=$YOUTUBE_WS_MODE qnum=$QNUM"

# DNS check (basic)
if command -v getent >/dev/null 2>&1; then
  if getent hosts discord.com >/dev/null 2>&1; then
    ok "DNS resolves discord.com"
  else
    warn "DNS cannot resolve discord.com (check system DNS/DoH)"
  fi
fi

# conflicting services
for svc in zapret.service zapret2.service goodbyeDPI.service; do
  if systemctl is-active --quiet "$svc" 2>/dev/null; then
    warn "conflicting service active: $svc"
  fi
done

echo
echo "Tip: run 'sudo ./zapret.sh status' and 'sudo ./zapret.sh firewall status' for more."
