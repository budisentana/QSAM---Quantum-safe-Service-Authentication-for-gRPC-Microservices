#!/usr/bin/env bash
# QSAM3: reconnect storms with the server under a CPU quota.
# Needs sudo (for systemd-run's system scope and `ip netns exec`; both
# benchmark processes run as you). Client and server run in separate
# namespaces pinned to disjoint cores, as in split-run.sh, with no netem.
# For each quota the server is started afresh in a transient scope:
#   systemd-run --scope -p CPUQuota=<Q>% -p CPUQuotaPeriodSec=10ms -- <server>
# The 10 ms period (default 100 ms) keeps throttling stalls short. The
# server is pinned to 2 hardware threads, so 200 % is no limit.
#
#   sudo scripts/netbench/qsam3.sh [OUT_DIR]
#
# Grid (override with space-separated lists in the environment):
#   QUOTAS="25 50 100 200"
# Per quota (override with CLIENT_FLAGS): systems B0,B1,B2,QSAM,
# QSAM-nocache; pods 10, 50, 100, 200; per system and pod count, 1
# warmup and 5 measured storms with 5 s of quiet before each; 4
# background clients; 30 s per-pod timeout.
#
# Results: OUT_DIR/q<Q>/<run-id>/ (env.json, storm.csv, storm_pods.csv.gz)
# plus OUT_DIR/q<Q>/quota.txt (the scope's quota and period as systemd
# reports them, and its cgroup cpu.max) and OUT_DIR/q<Q>/server.log.
# The server's env (in env.json under server_env) records cgroup_cpu_max,
# read inside the scope before `ip netns exec`, which hides
# /sys/fs/cgroup from the server.
# Summarize with: python3 analysis/qsam3.py OUT_DIR
#
# Rough duration with the defaults: 45 to 60 minutes (20 system and pod
# combinations per quota, each about 6 x 5 s of quiet plus the storms;
# longest at 25 % with 200 pods).
set -euo pipefail
source "$(dirname "$0")/common.sh"
source "$(dirname "$0")/netem.sh"
need_root
need_netns
need_build
cd "$REPO"

OUT=${1:-data/qsam3-$(date -u +%Y%m%dT%H%M%SZ)}
QUOTAS=${QUOTAS:-"25 50 100 200"}
CLIENT_FLAGS=${CLIENT_FLAGS:-"-storm -systems B0,B1,B2,QSAM,QSAM-nocache -storm-pods 10,50,100,200 -storm-n 5 -storm-warmup 1 -storm-gap 5s -storm-timeout 30s -storm-bg 4"}

as_user mkdir -p "$OUT"
netem_clear
QUOTA_PERIOD=${QUOTA_PERIOD:-10ms}
trap 'stop_server' EXIT

# Runs inside the scope: reads the scope's cpu.max, then execs the server
# command line with -cgroup-cpu-max appended (exec keeps SERVER_PID).
# shellcheck disable=SC2016
read_cpu_max='m=$(cat "/sys/fs/cgroup$(sed -n "s/^0:://p" /proc/self/cgroup)/cpu.max"); exec "$@" -cgroup-cpu-max "$m"'

for q in $QUOTAS; do
	dir="$OUT/q$q"
	unit="qsam3-server-q$q-$$"
	as_user mkdir -p "$dir"
	echo "== quota $q %"
	start_server "$dir/server.log" systemd-run --scope --quiet --collect --unit="$unit" \
		-p CPUQuota="$q%" -p CPUQuotaPeriodSec="$QUOTA_PERIOD" -- sh -c "$read_cpu_max" sh
	sleep 1
	cg=$(systemctl show -P ControlGroup "$unit.scope")
	{
		systemctl show -p CPUQuotaPerSecUSec -p CPUQuotaPeriodUSec -p ControlGroup "$unit.scope"
		echo "cpu.max=$(cat "/sys/fs/cgroup$cg/cpu.max")"
	} | as_user tee "$dir/quota.txt"
	# shellcheck disable=SC2086
	run_client -out "$dir" -label "QSAM3 server CPUQuota=${q}%" $CLIENT_FLAGS
	stop_server
done
echo "QSAM3 done: $OUT"
