#!/usr/bin/env bash
set -eu
cd -- "$(dirname -- "$0")"
case ${1:-tui} in
  tui) exec ./bin/zapret-tui ;;
  autostart) exec bash ./scripts/autostart.sh ;;
  test) exec ./bin/zapret-tui test ;;
  dns-check|dns-apply|dns-clear) exec ./bin/zapret-tui "$1" ;;
  start|stop|restart|reload|status|check|recover) exec ./scripts/daemon.sh "$@" ;;
  diag) exec ./scripts/diag.sh ;;
  firewall) shift; exec ./scripts/firewall.sh "$@" ;;
  ipset|hosts|self) exec ./scripts/update.sh "$@" ;;
  *) echo 'zapret.sh [tui|test|status|check [all]|start|stop|restart|autostart|recover|diag|dns-check|dns-apply|dns-clear|firewall status|ipset|hosts|self]' >&2; exit 2 ;;
esac
