#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091
source "$SCRIPT_DIR/lib.sh"
cd "$ROOT_DIR"

cmd_check() {
  load_config
  local nfq path
  nfq=$(find_nfqws2) || die "nfqws2 not found" "nfqws2 не найден"
  STATE_DIR=$(mktemp -d)
  trap 'rm -rf -- "$STATE_DIR"' EXIT
  local -a check_user=()
  if (( EUID == 0 )); then
    # nfqws2 reopens the IPSet after dropping privileges, even in dry-run.
    chgrp "$(id -g nobody)" "$STATE_DIR"
    chmod 710 "$STATE_DIR"
    check_user=(--user=nobody)
  fi
  RUNTIME_PROFILE=$STATE_DIR/args
  if [[ ${2:-} == all ]]; then
    for path in profiles/*.conf; do
      STRATEGY=${path##*/}; STRATEGY=${STRATEGY%.conf}
      check_one
    done
  else
    check_one
  fi
}

check_one() {
  build_runtime_args
  if (( EUID == 0 )); then
    chgrp --reference="$STATE_DIR" "$STATE_DIR/ipset.runtime.txt"
    chmod 640 "$STATE_DIR/ipset.runtime.txt"
  fi
  mapfile -t args < "$RUNTIME_PROFILE"
  if ! "$nfq" --dry-run "${check_user[@]}" "--qnum=$QNUM" "${args[@]}" > "$STATE_DIR/check.log" 2>&1; then
    cat "$STATE_DIR/check.log" >&2
    die "$STRATEGY failed" "Ошибка проверки: $STRATEGY"
  fi
  log "OK: $STRATEGY"
}

cmd_start() {
  need_root
  check_system_service
  load_config
  adopt_legacy_process || true
  if unverified_process || unmatched_process; then
    die "PID identity is missing; remove the stale marker after checking the process" "Отсутствует идентификатор PID; проверьте процесс и удалите устаревший marker"
  fi
  if is_running; then
    log "nfqws2 is already running (pid $(current_pid))" "nfqws2 уже работает (PID $(current_pid))"
    exit 0
  fi

  local nfq
  if ! nfq="$(find_nfqws2)"; then
    die "nfqws2 binary not found. Build it (see README) or set NFQWS2_BIN in config.env." "nfqws2 не найден. Соберите его (см. README) или задайте NFQWS2_BIN в config.env."
  fi

  build_runtime_args

  # Build command
  local -a cmd
  cmd=("$nfq" "--qnum=$QNUM")
  if [[ -n ${SUDO_UID:-} && $SUDO_UID != 0 ]]; then
    cmd+=("--uid=$SUDO_UID:$SUDO_GID")
  elif [[ $ROOT_DIR == /opt/zapret-linux ]]; then
    cmd+=(--user=nobody)
  fi
  [[ $DEBUG_LOG == 0 ]] || cmd+=(--debug=1)

  # Read runtime args (one per line)
  while IFS= read -r line || [[ -n "$line" ]]; do
    [[ -z "$line" ]] && continue
    cmd+=("$line")
  done < "$RUNTIME_PROFILE"

  "${cmd[@]}" --dry-run > "$NFQWS2_LOG" 2>&1 || { cat "$NFQWS2_LOG"; exit 1; }
  local config=$CONFIG_FILE
  [[ -f $config ]] || config=$DEFAULT_CONFIG
  install -m 600 "$config" "$STATE_DIR/active.env"

  # Apply firewall first
  "$SCRIPT_DIR/firewall.sh" apply

  # Start nfqws2
  : > "$NFQWS2_LOG"
  nohup "${cmd[@]}" 8<&- 9<&- </dev/null >>"$NFQWS2_LOG" 2>&1 &
  local pid=$!
  echo "$pid" > "$PID_FILE"
  local start
  start=$(awk '{print $22}' "/proc/$pid/stat" 2>/dev/null || true)
  [[ $start =~ ^[0-9]+$ ]] || { kill "$pid" 2>/dev/null || true; rm -f "$PID_FILE"; "$SCRIPT_DIR/firewall.sh" clear || true; die "Could not identify nfqws2 process" "Не удалось проверить процесс nfqws2"; }
  echo "$start" > "$START_FILE"

  # Small health check
  sleep 0.3
  if ! kill -0 "$pid" 2>/dev/null; then
    rm -f "$PID_FILE"
    rm -f "$START_FILE"
    "$SCRIPT_DIR/firewall.sh" clear || true
    echo "--- nfqws2 output ---" >&2
    tail -n 60 "$NFQWS2_LOG" >&2 || true
    die "nfqws2 failed to start (see log above)" "Не удалось запустить nfqws2 (см. журнал выше)"
  fi

  log "started nfqws2 (pid $pid, strategy=$STRATEGY, qnum=$QNUM)" "Запущен nfqws2 (PID $pid, стратегия=$STRATEGY, очередь=$QNUM)"
  log "log: $NFQWS2_LOG" "Журнал: $NFQWS2_LOG"
}

check_system_service() {
  if [[ $ROOT_DIR != /opt/zapret-linux && -f /etc/systemd/system/zapret-linux.service ]] && systemctl is-active --quiet zapret-linux.service; then
    die 'Stop the system service first: sudo systemctl stop zapret-linux' 'Сначала остановите системную службу: sudo systemctl stop zapret-linux'
  fi
}

cmd_stop() {
  need_root
  check_system_service
  adopt_legacy_process || true
  if unverified_process || unmatched_process; then
    die "PID identity is missing; refuse to stop an unknown process" "Отсутствует идентификатор PID; неизвестный процесс не остановлен"
  fi
  if is_running; then
    local pid
    pid="$(current_pid)"
    kill "$pid" 2>/dev/null || true
    # wait a bit
    for _ in 1 2 3 4 5; do
      if kill -0 "$pid" 2>/dev/null; then sleep 0.2; else break; fi
    done
    if kill -0 "$pid" 2>/dev/null; then
      kill -9 "$pid" 2>/dev/null || true
    fi
    rm -f "$PID_FILE"
    rm -f "$START_FILE"
    log "stopped nfqws2 (pid $pid)" "Остановлен nfqws2 (PID $pid)"
  else
    log "nfqws2 is not running" "nfqws2 не запущен"
    rm -f "$PID_FILE"
    rm -f "$START_FILE"
  fi
  "$SCRIPT_DIR/firewall.sh" clear
}

cmd_restart() {
  cmd_stop
  cmd_start
}

cmd_status() {
  local service=/opt/zapret-linux/.state
  if [[ $ROOT_DIR != /opt/zapret-linux ]] && PID_FILE=$service/nfqws2.pid START_FILE=$service/nfqws2.start is_running; then
    echo "running (pid $(<"$service/nfqws2.pid"), systemd: zapret-linux.service)"
    echo "log: $service/nfqws2.out.log"
    return
  fi
  load_config
  adopt_legacy_process || true
  if is_running; then
    echo "running (pid $(current_pid))"
    echo "strategy: $STRATEGY"
    echo "game_filter: $GAME_FILTER_MODE (tcp=$GAME_FILTER_TCP_RANGE udp=$GAME_FILTER_UDP_RANGE)"
    echo "ipset: $IPSET_MODE"
    echo "youtube_ws: $YOUTUBE_WS_MODE"
    echo "qnum: $QNUM"
    echo "log: $NFQWS2_LOG"
  else
    echo "stopped"
    echo "strategy: $STRATEGY"
    echo "game_filter: $GAME_FILTER_MODE"
    echo "ipset: $IPSET_MODE"
    echo "youtube_ws: $YOUTUBE_WS_MODE"
  fi
}

cmd_reload() {
  # For nfqws2 the reliable way is restart (it reads config/args at start)
  cmd_restart
}

backup=$STATE_DIR/pre-test.env
inactive=$STATE_DIR/pre-test.stopped
case ${1:-} in
  check|status) ;;
  *)
    need_root
    case ${1:-} in test-*) ;; *) lock_project ;; esac
    exec 8<"$SCRIPT_DIR"
    flock -w 5 8 || die "A service operation is already in progress" "Операция управления уже выполняется"
    export ZAPRET_DAEMON_LOCKED=1
    if [[ ${1:-} == start || ${1:-} == restart || ${1:-} == reload ]] && [[ -e $backup || -e $inactive ]]; then
      die "Interrupted test. Run sudo ./zapret.sh recover" "Незавершённый тест. Выполните sudo ./zapret.sh recover"
    fi ;;
esac

case "${1:-}" in
  test-inactive)
    if is_running || [[ -e $backup || -e $inactive ]]; then die "State changed" "Состояние изменилось"; fi
    touch "$inactive" ;;
  test-stop) [[ -f $backup || -f $inactive ]] || die "No active test" "Нет активного теста"; cmd_stop ;;
  test-finish)
    if is_running || [[ -e $APPLIED_FW ]]; then die "Service is still running" "Служба не остановлена"; fi
    rm -f "$inactive" ;;
  recover)
    [[ -f $backup || -f $inactive ]] || die "No interrupted tests" "Нет прерванных тестов"
    cmd_stop
    if [[ -f $backup ]]; then
      export CONFIG_FILE=$backup
      cmd_start
      rm -f "$backup"
    fi
    rm -f "$inactive"
    log "Previous state restored" "Исходное состояние восстановлено" ;;
  test-backup)
    need_root
    is_running || die "Process stopped" "Процесс остановлен"
    [[ ! -e $STATE_DIR/pre-test.env ]] || die "Previous backup exists: .state/pre-test.env" "Уже есть резервная копия: .state/pre-test.env"
    install -m 600 "$STATE_DIR/active.env" "$backup.tmp"
    mv "$backup.tmp" "$backup" ;;
  test-restore)
    need_root
    export CONFIG_FILE=$STATE_DIR/pre-test.env
    [[ -f $CONFIG_FILE ]] || die "No backup" "Резервная копия отсутствует"
    if is_running; then die "Process still running" "Процесс ещё работает"; fi
    cmd_start
    rm -f "$CONFIG_FILE" ;;
  test-start)
    [[ -f $backup || -f $inactive ]] || die "No active test" "Нет активного теста"
    CONFIG_FILE=${2:?}; export CONFIG_FILE; cmd_start ;;
  check)   cmd_check "$@" ;;
  start)   cmd_start ;;
  stop)    cmd_stop ;;
  restart) cmd_restart ;;
  reload)  cmd_reload ;;
  status)  cmd_status ;;
  *)
    echo "Usage: $0 {start|stop|restart|reload|status}" >&2
    exit 2
    ;;
esac
