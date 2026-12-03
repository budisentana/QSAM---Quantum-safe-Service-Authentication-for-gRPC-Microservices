#!/usr/bin/env bash
# Set or clear netem on both veth ends. Needs sudo.
#
#   sudo scripts/netbench/netem.sh set DELAY_MS RATE_MBIT LOSS_PCT
#   sudo scripts/netbench/netem.sh clear | show
#
# The same netem is applied to the egress of both ends, so each direction
# gets DELAY_MS of delay, RATE_MBIT of bandwidth and LOSS_PCT of loss:
# the round-trip time is 2 x DELAY_MS.
set -euo pipefail
source "$(dirname "$0")/common.sh"

# netem_set D R L: used by qsam4.sh too.
netem_set() {
	local d=$1 r=$2 l=$3
	for pair in "$NS_SRV:$IF_SRV" "$NS_CLI:$IF_CLI"; do
		tc -n "${pair%%:*}" qdisc replace dev "${pair#*:}" root netem \
			delay "${d}ms" rate "${r}mbit" loss "${l}%" limit 100000
	done
}

netem_clear() {
	for pair in "$NS_SRV:$IF_SRV" "$NS_CLI:$IF_CLI"; do
		tc -n "${pair%%:*}" qdisc del dev "${pair#*:}" root 2>/dev/null || true
	done
}

netem_show() {
	for pair in "$NS_SRV:$IF_SRV" "$NS_CLI:$IF_CLI"; do
		tc -n "${pair%%:*}" qdisc show dev "${pair#*:}"
	done
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
	need_root
	need_netns
	case "${1:-}" in
	set) [ $# = 4 ] || die "usage: sudo $0 set DELAY_MS RATE_MBIT LOSS_PCT"; netem_set "$2" "$3" "$4"; netem_show ;;
	clear) netem_clear ;;
	show) netem_show ;;
	*) die "usage: sudo $0 set DELAY_MS RATE_MBIT LOSS_PCT | clear | show" ;;
	esac
fi
