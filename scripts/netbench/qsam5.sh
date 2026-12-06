#!/usr/bin/env bash
# QSAM5: issuer independence. The same QSAM handshake and interceptors
# with four credential issuers: ML-DSA-44, ML-DSA-65 (default),
# ML-DSA-87 and Ed25519 (classical reference). Needs sudo (for `ip netns
# exec` only; every process runs as you).
#
#   sudo scripts/netbench/qsam5.sh [OUT_DIR]
#
# Steps:
#   1. codepath.txt: the commit, the git tree ids of qsam/handshake and
#      qsam/interceptor, their diff since QSAM5_BASE (the commit before
#      the issuer variants; expected empty), and the tests that run the
#      same handshake with every issuer (build/bench.test).
#   2. micro.txt: issuer sign and peer verify micro-benchmarks, with the
#      credential, signature and issuer key sizes, pinned to one CPU as
#      experiments/micro was (taskset -c MICRO_CPU; -benchtime 2s
#      -count 5); env.txt records the machine state.
#   3. Split run, no netem, as QSAM1 (split-run.sh): setup only, systems
#      QSAM5-mldsa44, -mldsa65, -mldsa87 and -ed25519 (server credential
#      cache off, cred_B from the registry), 3 repetitions of 30 warmup
#      and 300 measured setups; results in OUT_DIR/<run-id>/.
#
# Override with MICRO_CPU (default 4), MICRO_FLAGS, CLIENT_FLAGS and
# QSAM5_BASE. Summarize with: python3 analysis/qsam5.py OUT_DIR
#
# Rough duration with the defaults: about 2.5 minutes (micro-benchmarks
# 8 x 5 x 2 s, about 1.5 to 2 min; setups 3 x 4 x 330, about 20 s in a
# loopback smoke test).
set -euo pipefail
source "$(dirname "$0")/common.sh"
source "$(dirname "$0")/netem.sh"
need_root
need_netns
need_build
cd "$REPO"

MICRO_BIN=$REPO/build/micro.test
BENCH_BIN=$REPO/build/bench.test
[ -x "$MICRO_BIN" ] && [ -x "$BENCH_BIN" ] || die "missing $MICRO_BIN or $BENCH_BIN: run scripts/netbench/build.sh (no sudo)"
grep -q '"qsam5_issuers"' "$FIXTURE" || die "$FIXTURE has no QSAM5 issuers: run scripts/netbench/build.sh (no sudo)"

OUT=${1:-data/qsam5-$(date -u +%Y%m%dT%H%M%SZ)}
MICRO_CPU=${MICRO_CPU:-4}
MICRO_FLAGS=${MICRO_FLAGS:-"-test.run ^\$ -test.bench Issuer -test.benchtime 2s -test.count 5"}
CLIENT_FLAGS=${CLIENT_FLAGS:-"-systems QSAM5-mldsa44,QSAM5-mldsa65,QSAM5-mldsa87,QSAM5-ed25519 -skip rpc -reps 3 -setup-n 300 -setup-warmup 30"}
QSAM5_BASE=${QSAM5_BASE:-9484454}
as_user mkdir -p "$OUT"
# git as you, with your HOME (sudo's /root is not readable to you).
ugit() { as_user env HOME="$(getent passwd "$SUDO_USER" | cut -d: -f6)" git "$@"; }

echo "== code path"
{
	echo "commit $(ugit rev-parse HEAD)"
	echo "uncommitted changes (tracked files):"
	ugit status --porcelain --untracked-files=no
	for d in qsam/handshake qsam/interceptor qsam/credential; do
		echo "tree HEAD:$d $(ugit rev-parse "HEAD:$d")"
	done
	echo "diff --stat $QSAM5_BASE..HEAD -- qsam/handshake qsam/interceptor (empty: unchanged):"
	ugit diff --stat "$QSAM5_BASE" HEAD -- qsam/handshake qsam/interceptor
	echo "tests (build/bench.test, run in experiments/bench):"
	as_user sh -c 'cd "$1" && exec "$2" -test.run "^(TestQSAM5SameCodePath|TestHandshakeIssuerAgnostic)$" -test.v' \
		_ "$REPO/experiments/bench" "$BENCH_BIN"
} 2>&1 | as_user tee "$OUT/codepath.txt"

echo "== micro-benchmarks on CPU $MICRO_CPU"
{
	date
	uptime
	cat build/go-version.txt
	uname -r
	ugit rev-parse HEAD
	cat /sys/devices/system/cpu/cpu0/cpufreq/scaling_governor
	cat /sys/devices/system/cpu/intel_pstate/no_turbo
	echo "taskset -c $MICRO_CPU build/micro.test $MICRO_FLAGS"
} 2>&1 | as_user tee "$OUT/env.txt" >/dev/null
# shellcheck disable=SC2086
as_user taskset -c "$MICRO_CPU" "$MICRO_BIN" $MICRO_FLAGS 2>&1 | as_user tee "$OUT/micro.txt"

echo "== setups"
netem_clear
start_server "$OUT/server.log"
# shellcheck disable=SC2086
run_client -out "$OUT" -label "QSAM5 split, no netem" $CLIENT_FLAGS
stop_server
echo "QSAM5 done: $OUT"
