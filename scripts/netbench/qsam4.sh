#!/usr/bin/env bash
# QSAM4: setup and per-RPC cost under emulated network conditions.
# Needs sudo (for tc and `ip netns exec`; both benchmark processes run as
# you). Client and server run in separate namespaces pinned to disjoint
# cores, as in split-run.sh; netem is set on both veth ends before each
# condition (see netem.sh: each direction gets the delay, so RTT = 2 x
# DELAY).
#
#   sudo scripts/netbench/qsam4.sh [OUT_DIR]
#
# Grid (override with space-separated lists in the environment):
#   DELAYS="1 10 50 100" RATES="1 10 100" LOSSES="0 1" REPS=1
# Per condition (override with CLIENT_FLAGS):
#   systems B0,B1,B2,QSAM,QSAM-fetch; payloads 0 and 16384; 30 setups
#   (3 warmup); 200 sequential calls (20 warmup); 5 s at 32 workers.
#
# Results: OUT_DIR/rep<k>/d<D>ms_r<R>mbit_l<L>pct/<run-id>/ (the usual
# qsambench files) plus netem.txt (qdiscs and a ping) per condition.
# Summarize with: python3 analysis/qsam4.py OUT_DIR
#
# Rough duration with the defaults: 2.5 to 3 hours for REPS=1, dominated
# by the 100 ms and 1 Mbit/s conditions.
set -euo pipefail
source "$(dirname "$0")/common.sh"
source "$(dirname "$0")/netem.sh"
need_root
need_netns
need_build
cd "$REPO"

OUT=${1:-data/qsam4-$(date -u +%Y%m%dT%H%M%SZ)}
DELAYS=${DELAYS:-"1 10 50 100"}
RATES=${RATES:-"1 10 100"}
LOSSES=${LOSSES:-"0 1"}
REPS=${REPS:-1}
CLIENT_FLAGS=${CLIENT_FLAGS:-"-systems B0,B1,B2,QSAM,QSAM-fetch -payloads 0,16384 -reps 1 -setup-n 30 -setup-warmup 3 -rpc-m 200 -rpc-warmup 20 -conc 32 -dur 5s"}

as_user mkdir -p "$OUT"
netem_clear
start_server "$OUT/server.log"
trap 'stop_server; netem_clear' EXIT # replaces start_server's trap

for rep in $(seq 1 "$REPS"); do
	for d in $DELAYS; do
		for r in $RATES; do
			for l in $LOSSES; do
				cond="d${d}ms_r${r}mbit_l${l}pct"
				dir="$OUT/rep$rep/$cond"
				as_user mkdir -p "$dir"
				netem_set "$d" "$r" "$l"
				{
					date -u +%FT%TZ
					netem_show
					ip netns exec "$NS_CLI" ping -c 5 -i 0.2 -q "$IP_SRV" || true
				} | as_user tee "$dir/netem.txt" >/dev/null
				echo "== rep $rep $cond"
				# shellcheck disable=SC2086
				run_client -out "$dir" -label "QSAM4 delay=${d}ms rate=${r}mbit loss=${l}% (each direction)" $CLIENT_FLAGS
			done
		done
	done
done
echo "QSAM4 done: $OUT"
