#!/usr/bin/env bash
set -euo pipefail

# Resolve project root (zapret-linux/)
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd -- "$SCRIPT_DIR/.." && pwd)"

CONFIG_FILE="${CONFIG_FILE:-$ROOT_DIR/config.env}"
DEFAULT_CONFIG="$ROOT_DIR/config.default.env"
STATE_DIR="${STATE_DIR:-$ROOT_DIR/.state}"
PID_FILE="$STATE_DIR/nfqws2.pid"
START_FILE="$STATE_DIR/nfqws2.start"
LOG_FILE="${LOG_FILE:-$STATE_DIR/nfqws2.log}"
NFQWS2_LOG="$STATE_DIR/nfqws2.out.log"
RUNTIME_PROFILE="$STATE_DIR/runtime.conf"
APPLIED_FW="$STATE_DIR/applied.fwtype"

mkdir -p "$STATE_DIR"

ui_lang=en
if [[ -f $ROOT_DIR/.language ]] && grep -qx ru "$ROOT_DIR/.language"; then ui_lang=ru; fi
# An optional second message supplies the Russian version.
say() {
  if [[ $ui_lang == ru && $# == 2 ]]; then printf '%s\n' "$2"; else printf '%s\n' "$1"; fi
}

lock_project() {
  exec 9<"$ROOT_DIR"
  flock -n 9 || die "Another operation is in progress. Wait for it to finish." "Выполняется другая операция. Дождитесь её завершения."
}

log()  { printf '[zapret-linux] '; say "$@"; }
warn() { printf '[zapret-linux] WARN: ' >&2; say "$@" >&2; }
die()  { printf '[zapret-linux] ERROR: ' >&2; say "$@" >&2; exit 1; }

need_root() {
  if [[ ${EUID:-$(id -u)} -ne 0 ]]; then
    die "This action requires root. Re-run with sudo." "Требуются права root. Повторите с sudo."
  fi
}

load_config() {
  local file="$CONFIG_FILE" key value
  [[ -f $file ]] || file="$DEFAULT_CONFIG"
  while IFS='=' read -r key value || [[ -n $key ]]; do
    case "$key" in
      ''|'#'*) continue ;;
      STRATEGY|GAME_FILTER_MODE|GAME_FILTER_TCP_RANGE|GAME_FILTER_UDP_RANGE|IPSET_MODE|YOUTUBE_WS_MODE|QNUM|FWTYPE|NFQWS2_BIN|EXTRA_ARGS|DEBUG_LOG)
        value=${value#\"}; value=${value%\"}
        printf -v "$key" '%s' "$value" ;;
      *) die "Unknown setting: $key" "Неизвестная настройка: $key" ;;
    esac
  done < "$file"
  STRATEGY="${STRATEGY:-general}"
  GAME_FILTER_MODE="${GAME_FILTER_MODE:-disabled}"
  GAME_FILTER_TCP_RANGE="${GAME_FILTER_TCP_RANGE:-1024-65535}"
  GAME_FILTER_UDP_RANGE="${GAME_FILTER_UDP_RANGE:-1024-65535}"
  IPSET_MODE="${IPSET_MODE:-loaded}"
  YOUTUBE_WS_MODE="${YOUTUBE_WS_MODE:-disabled}"
  QNUM="${QNUM:-200}"
  FWTYPE="${FWTYPE:-auto}"
  NFQWS2_BIN="${NFQWS2_BIN:-}"
  EXTRA_ARGS="${EXTRA_ARGS:-}"
  DEBUG_LOG="${DEBUG_LOG:-0}"
  [[ $QNUM =~ ^[0-9]{1,5}$ && 10#$QNUM -le 65535 ]] || die "Invalid QNUM" "Неверное значение QNUM"
  [[ $STRATEGY != */* ]] || die "Invalid profile" "Неверный профиль"
  for value in "$GAME_FILTER_TCP_RANGE" "$GAME_FILTER_UDP_RANGE"; do
    [[ $value =~ ^[0-9]+(-[0-9]+)?$ ]] || die "Invalid port range" "Неверный диапазон портов"
    local first=${value%-*} last=${value#*-}
    [[ $value == *-* ]] || last=$first
    (( 10#$first >= 1 && 10#$first <= 65535 && 10#$last >= 1 && 10#$last <= 65535 && 10#$first <= 10#$last )) || die "Invalid port range" "Неверный диапазон портов"
  done
}

detect_fwtype() {
  if [[ "$FWTYPE" == "nftables" || "$FWTYPE" == "iptables" ]]; then
    echo "$FWTYPE"
    return
  fi
  if command -v nft >/dev/null 2>&1; then
    echo "nftables"
  elif command -v iptables >/dev/null 2>&1; then
    echo "iptables"
  else
    die "Neither nftables nor iptables found." "Не найдены nftables и iptables."
  fi
}

find_nfqws2() {
  if [[ -n "$NFQWS2_BIN" ]]; then
    [[ -x "$NFQWS2_BIN" ]] || die "NFQWS2_BIN is set but not executable: $NFQWS2_BIN" "Нет прав на запуск NFQWS2_BIN: $NFQWS2_BIN"
    echo "$NFQWS2_BIN"
    return
  fi
  local candidates=(
    "$ROOT_DIR/bin/nfqws2"
    "$ROOT_DIR/vendor/zapret2/nfq2/nfqws2"
    "/opt/zapret2/nfq2/nfqws2"
    "/usr/local/bin/nfqws2"
    "/usr/bin/nfqws2"
  )
  local c
  for c in "${candidates[@]}"; do
    if [[ -x "$c" ]]; then
      echo "$c"
      return
    fi
  done
  return 1
}

profile_path() {
  local name="$1"
  local p="$ROOT_DIR/profiles/${name}.conf"
  [[ -f "$p" ]] || die "Profile not found: $p" "Профиль не найден: $p"
  echo "$p"
}

list_profiles() {
  ls -1 "$ROOT_DIR/profiles" 2>/dev/null | sed 's/\.conf$//' | sort
}

# Compute effective game filter values (what gets substituted into profile)
compute_game_filter() {
  case "$GAME_FILTER_MODE" in
    all)
      GAME_FILTER_TCP="$GAME_FILTER_TCP_RANGE"
      GAME_FILTER_UDP="$GAME_FILTER_UDP_RANGE"
      ;;
    tcp)
      GAME_FILTER_TCP="$GAME_FILTER_TCP_RANGE"
      GAME_FILTER_UDP="12"  # dead port, effectively disabled
      ;;
    udp)
      GAME_FILTER_TCP="12"
      GAME_FILTER_UDP="$GAME_FILTER_UDP_RANGE"
      ;;
    disabled|*)
      GAME_FILTER_TCP="12"
      GAME_FILTER_UDP="12"
      GAME_FILTER_MODE="disabled"
      ;;
  esac
}

# Compute youtube ws options/profile fragments (mirrors service.bat logic, adapted for Linux)
compute_youtube_ws() {
  YOUTUBE_WS_OPTIONS=""
  YOUTUBE_WS_PROFILE=""
  case "$YOUTUBE_WS_MODE" in
    ws-fake)
      YOUTUBE_WS_OPTIONS='--ipcache-hostname=1 --lua-init=@'"$ROOT_DIR"'/lua/wssize-retry.lua --blob=gz:0x00000000'
      YOUTUBE_WS_PROFILE='--name=GooglevideoWS --filter-tcp=443 --hostlist-domains=googlevideo.com --payload=all --lua-desync=wssize_first_retry --lua-desync=wssize_fixer:wsize=1:scale=1 --payload=tls_client_hello --lua-desync=fake:blob=gz:tcp_seq=-10000:tcp_ack=-66000:ip_id=zero:repeats=5 --lua-desync=multidisorder:pos=1,midsld:ip_id=zero --new'
      ;;
    ws-disorder)
      YOUTUBE_WS_OPTIONS='--ipcache-hostname=1 --lua-init=@'"$ROOT_DIR"'/lua/wssize-retry.lua'
      YOUTUBE_WS_PROFILE='--name=GooglevideoWS --filter-tcp=443 --hostlist-domains=googlevideo.com --payload=all --lua-desync=wssize_first_retry --lua-desync=wssize_fixer:wsize=1:scale=1 --payload=tls_client_hello --lua-desync=multidisorder:pos=1,midsld-1:ip_id=zero --new'
      ;;
    ws-disorder2)
      YOUTUBE_WS_OPTIONS='--ipcache-hostname=1 --lua-init=@'"$ROOT_DIR"'/lua/wssize-retry.lua'
      YOUTUBE_WS_PROFILE='--name=GooglevideoWS --filter-tcp=443 --hostlist-domains=googlevideo.com --payload=all --lua-desync=wssize_first_retry --lua-desync=wssize_fixer:wsize=1:scale=1 --payload=tls_client_hello --lua-desync=multidisorder:pos=1,sld+2,midsld+2,endhost-3:ip_id=zero --new'
      ;;
    disabled|*)
      YOUTUBE_WS_MODE="disabled"
      YOUTUBE_WS_OPTIONS=""
      YOUTUBE_WS_PROFILE=""
      ;;
  esac
}

# Prepare ipset file according to mode
prepare_ipset() {
  local src="$ROOT_DIR/lists/ipset-all.txt"
  local out="$STATE_DIR/ipset.runtime.txt"
  case "$IPSET_MODE" in
    any)
      : > "$out"
      ;;
    none)
      printf '203.0.113.113/32\n' > "$out"
      ;;
    loaded|*)
      IPSET_MODE="loaded"
      if [[ -f "$src" ]]; then
        cp "$src" "$out"
      else
        die "Missing $src" "Отсутствует $src"
      fi
      ;;
  esac
  echo "$out"
}

# Build the final nfqws2 argument list into RUNTIME_PROFILE (one arg per line for safe reading)
build_runtime_args() {
  local profile
  profile="$(profile_path "$STRATEGY")"
  compute_game_filter
  compute_youtube_ws
  local ipset_file
  ipset_file="$(prepare_ipset)"

  local raw
  raw="$(cat "$profile")"

  python3 - "$raw" "$RUNTIME_PROFILE" "$ROOT_DIR" "$ipset_file" "$GAME_FILTER_TCP" "$GAME_FILTER_UDP" "$YOUTUBE_WS_OPTIONS" "$YOUTUBE_WS_PROFILE" "$EXTRA_ARGS" <<'PY'
import shlex, sys
raw,out,root,ips,tcp,udp,options,profile,extra=sys.argv[1:]
args=[]
for token in shlex.split(raw):
    if token=='${YOUTUBE_WS_OPTIONS}':
        args.extend(shlex.split(options.replace(root,'${ROOT}')))
    elif token=='${YOUTUBE_WS_PROFILE}':
        args.extend(shlex.split(profile))
    else:
        args.append(token)
with open(out,'w') as f:
    for a in args + shlex.split(extra):
        a=a.replace('${LISTS}/ipset-all.txt',ips).replace('${GAME_FILTER_TCP}',tcp).replace('${GAME_FILTER_UDP}',udp)
        for k,v in [('ROOT',root),('LUA',root+'/lua'),('LISTS',root+'/lists'),('BIN',root+'/bin')]:
            a=a.replace('${'+k+'}',v)
        if '${' in a or '\n' in a: raise ValueError(a)
        print(a,file=f)
PY
}

is_running() {
  if [[ -f "$PID_FILE" ]]; then
    local pid
    pid="$(cat "$PID_FILE" 2>/dev/null || true)"
    local start expected
    expected="$(cat "$START_FILE" 2>/dev/null || true)"
    start="$(awk '{print $22}' "/proc/$pid/stat" 2>/dev/null || true)"
    if [[ $pid =~ ^[1-9][0-9]*$ && $expected =~ ^[0-9]+$ && $start == "$expected" && -r /proc/$pid/comm && $(<"/proc/$pid/comm") == nfqws2 ]]; then
      return 0
    fi
  fi
  return 1
}

unverified_process() {
  [[ -f "$PID_FILE" && ! -f "$START_FILE" ]] || return 1
  local pid
  pid="$(cat "$PID_FILE" 2>/dev/null || true)"
  [[ $pid =~ ^[1-9][0-9]*$ && -r /proc/$pid/comm && $(<"/proc/$pid/comm") == nfqws2 ]]
}

adopt_legacy_process() {
  [[ -f "$PID_FILE" && ! -f "$START_FILE" ]] || return 1
  local pid exe expected start
  pid="$(cat "$PID_FILE" 2>/dev/null || true)"
  [[ $pid =~ ^[1-9][0-9]*$ && -r /proc/$pid/comm && $(<"/proc/$pid/comm") == nfqws2 ]] || return 1
  exe="$(readlink -f "/proc/$pid/exe" 2>/dev/null || true)"
  [[ -n "$exe" ]] || exe="$(tr '\0' '\n' < "/proc/$pid/cmdline" 2>/dev/null | sed -n '1p')"
  expected="$(readlink -f "$ROOT_DIR/bin/nfqws2" 2>/dev/null || true)"
  [[ -n "$expected" && "$exe" == "$expected" ]] || return 1
  start="$(awk '{print $22}' "/proc/$pid/stat" 2>/dev/null || true)"
  [[ $start =~ ^[0-9]+$ ]] || return 1
  printf '%s\n' "$start" > "$START_FILE"
}

unmatched_process() {
  [[ -f "$PID_FILE" && -f "$START_FILE" ]] || return 1
  local pid
  pid="$(cat "$PID_FILE" 2>/dev/null || true)"
  [[ $pid =~ ^[1-9][0-9]*$ && -r /proc/$pid/comm && $(<"/proc/$pid/comm") == nfqws2 ]] || return 1
  ! is_running
}

current_pid() {
  if is_running; then
    cat "$PID_FILE"
  else
    echo ""
  fi
}
