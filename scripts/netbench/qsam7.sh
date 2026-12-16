#!/usr/bin/env bash
# QSAM7: baseline B3 (ML-DSA-65 bearer token with a server cache of
# verified tokens) next to B1, B2 and QSAM, with QSAM's server-enforced
# session limits (spec Section 6.1) on. Three parts, each reusing an
# earlier experiment's script and settings:
#
#   split/  setup and per-RPC cost, no netem (as QSAM1/QSAM2), 3 reps
#   net/    QSAM4 grid without loss: delays 1 10 50 100 ms, rates 1 10 100 Mbit/s
#   storm/  QSAM3 storms, 50 and 200 pods, quotas 25 50 100 200 %
#
# Build first (no sudo), with the namespaces up:
#   scripts/netbench/build.sh
#   sudo scripts/netbench/netns.sh up
#   sudo scripts/netbench/qsam7.sh [OUT_DIR]
#
# Rough duration: 1.5 hours (about 10 min, 60 min and 25 min).
# Summarize with: python3 analysis/qsam7.py OUT_DIR
set -euo pipefail
here=$(dirname "$0")
source "$here/common.sh"
need_root
need_netns
need_build
cd "$REPO"

OUT=${1:-data/qsam7-$(date -u +%Y%m%dT%H%M%SZ)}
as_user mkdir -p "$OUT/split" "$OUT/net" "$OUT/storm"

echo "== QSAM7 part 1/3: split run, no netem"
"$here/split-run.sh" -out "$OUT/split" -systems B1,B2,B3,QSAM -reps 3

echo "== QSAM7 part 2/3: network conditions, no loss"
DELAYS="1 10 50 100" RATES="1 10 100" LOSSES="0" REPS=1 \
	CLIENT_FLAGS="-systems B1,B2,B3,QSAM -payloads 0,16384 -reps 1 -setup-n 30 -setup-warmup 3 -rpc-m 200 -rpc-warmup 20 -conc 32 -dur 5s" \
	"$here/qsam4.sh" "$OUT/net"

echo "== QSAM7 part 3/3: reconnect storms"
QUOTAS="25 50 100 200" \
	CLIENT_FLAGS="-storm -systems B1,B2,B3,QSAM-nocache -storm-pods 50,200 -storm-n 5 -storm-warmup 1 -storm-gap 5s -storm-timeout 30s -storm-bg 4" \
	"$here/qsam3.sh" "$OUT/storm"

echo "QSAM7 done: $OUT"
echo "Summarize with: python3 analysis/qsam7.py $OUT"
