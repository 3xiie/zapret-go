#!/usr/bin/env bash
set -eu
cd -- "$(dirname -- "$0")"
case ${1:-tui} in
  tui) exec ./bin/zapret-tui ;;
  test) exec ./bin/zapret-tui test ;;
  start|stop|restart|reload|status|check|recover) exec ./scripts/daemon.sh "$@" ;;
  diag) exec ./scripts/diag.sh ;;
  firewall) shift; exec ./scripts/firewall.sh "$@" ;;
  ipset|hosts|self) exec ./scripts/update.sh "$@" ;;
  *) echo 'zapret.sh [tui|test|status|check [all]|start|stop|restart|recover|diag|firewall status|ipset|hosts|self]' >&2; exit 2 ;;
esac
