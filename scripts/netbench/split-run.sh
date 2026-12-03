#!/usr/bin/env bash
# One qsambench run with client and server in separate namespaces, pinned
# to disjoint cores, with no netem. Needs sudo (for `ip netns exec`
# only; both processes run as you).
#
#   sudo scripts/netbench/split-run.sh [qsambench client flags...]
#
# Example (full run, results in data/<run-id>/):
#   sudo scripts/netbench/split-run.sh -out data
set -euo pipefail
source "$(dirname "$0")/common.sh"
source "$(dirname "$0")/netem.sh"
need_root
need_netns
need_build
cd "$REPO"

netem_clear
log=$REPO/build/server-$(date -u +%Y%m%dT%H%M%SZ).log
start_server "$log"
run_client -label "split, no netem" "$@"
stop_server
echo "server log: $log"
