#!/usr/bin/env bash
set -euo pipefail
source "$(dirname -- "${BASH_SOURCE[0]}")/lib.sh"
fw=""
if [[ -s $APPLIED_FW ]]; then
  fw=$(<"$APPLIED_FW")
elif [[ ${1:-} == clear ]]; then
  fw=nftables
else
  load_config
  fw=$(detect_fwtype)
fi
chain=ZAPRET_LINUX
ports() {
  local proto=$1 base range
  if [[ $proto == tcp ]]; then
    base=80,443,2053,2083,2087,2096,8443
    range=$GAME_FILTER_TCP_RANGE
  else
    base=443,19294-19344,50000-50100
    range=$GAME_FILTER_UDP_RANGE
  fi
  if [[ $GAME_FILTER_MODE == all || $GAME_FILTER_MODE == "$proto" ]]; then base+=,$range; fi
  echo "$base"
}

clear_rules() {
  local tool
  case $fw in
    nftables)
      command -v nft >/dev/null || return 1
      if ! nft delete table inet zapret_linux 2>/dev/null; then
        nft list table inet zapret_linux >/dev/null 2>&1 || return 0
        return 1
      fi
      ;;
    iptables)
      for tool in iptables ip6tables; do
        command -v "$tool" >/dev/null || continue
        "$tool" -w -t mangle -S "$chain" >/dev/null 2>&1 || continue
        if "$tool" -w -t mangle -C OUTPUT -j "$chain" 2>/dev/null; then
          "$tool" -w -t mangle -D OUTPUT -j "$chain"
        fi
        "$tool" -w -t mangle -F "$chain"
        "$tool" -w -t mangle -X "$chain"
      done ;;
    *) die "Unknown firewall" "Неизвестный сетевой экран" ;;
  esac
  rm -f "$APPLIED_FW"
}

apply_rules() {
  local limit='' tool proto p
  local -a count=()
  load_config
  fw=$(detect_fwtype)
  if [[ -r /proc/sys/net/netfilter/nf_conntrack_acct && $(</proc/sys/net/netfilter/nf_conntrack_acct) == 1 ]]; then
    limit='ct original packets 1-30'
    count=(-m connbytes --connbytes-dir original --connbytes-mode packets --connbytes 1:30)
  else
    warn "conntrack accounting off: queueing all matching packets" "Учёт conntrack отключён: в очередь попадут все подходящие пакеты"
  fi
  if [[ -s $APPLIED_FW ]]; then clear_rules; fw=$(detect_fwtype); fi
  case $fw in
    nftables)
      trap 'clear_rules || true' ERR
      nft -f - <<EOF
table inet zapret_linux {
  set tcp_ports { type inet_service; flags interval; auto-merge; elements = { $(ports tcp) }; }
  set udp_ports { type inet_service; flags interval; auto-merge; elements = { $(ports udp) }; }
  chain output {
    type filter hook output priority mangle; policy accept;
    oifname "lo" return
    meta mark & 0x40000000 != 0 return
    tcp dport @tcp_ports $limit queue num $QNUM bypass
    udp dport @udp_ports $limit queue num $QNUM bypass
  }
}
EOF
      trap - ERR
      ;;
    iptables)
      for tool in iptables ip6tables; do
        command -v "$tool" >/dev/null || continue
        if "$tool" -w -t mangle -S "$chain" >/dev/null 2>&1; then die "$chain exists" "Цепочка $chain уже существует"; fi
      done
      trap 'clear_rules' ERR
      for tool in iptables ip6tables; do
        command -v "$tool" >/dev/null || continue
        "$tool" -w -t mangle -N "$chain"
        for proto in tcp udp; do
          p=$(ports "$proto")
          "$tool" -w -t mangle -A "$chain" ! -o lo -p "$proto" -m multiport --dports "${p//-/:}" "${count[@]}" -m mark ! --mark 0x40000000/0x40000000 -j NFQUEUE --queue-num "$QNUM" --queue-bypass
        done
        "$tool" -w -t mangle -A OUTPUT -j "$chain"
      done
      trap - ERR ;;
    *) die "Unknown firewall" "Неизвестный сетевой экран" ;;
  esac
  echo "$fw" > "$APPLIED_FW"
}

[[ ${BASH_SOURCE[0]} == "$0" ]] || return 0
if [[ ${1:-} != status && ${ZAPRET_DAEMON_LOCKED:-0} != 1 ]]; then lock_project; fi
case ${1:-} in
  apply) need_root; apply_rules ;;
  clear)
    need_root
    if [[ -s $APPLIED_FW ]]; then
      clear_rules
    else
      if command -v nft >/dev/null; then fw=nftables; clear_rules; fi
      if command -v iptables >/dev/null || command -v ip6tables >/dev/null; then fw=iptables; clear_rules; fi
    fi
    ;;
  status)
    echo "fwtype: $fw"
    if (( EUID != 0 )); then echo 'Use sudo to inspect rules'; exit 0; fi
    if [[ $fw == nftables ]]; then nft list table inet zapret_linux; else iptables -t mangle -S "$chain"; fi ;;
  *) exit 2 ;;
esac
