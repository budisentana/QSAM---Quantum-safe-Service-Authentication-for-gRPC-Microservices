#!/usr/bin/env bash
# Create or remove the two namespaces and the veth pair. Needs sudo.
#
#   sudo scripts/netbench/netns.sh up | down | status
#
# Segmentation offloads are turned off on both veth ends so that netem
# delays, rate-limits and drops real 1500-byte packets rather than 64 KB
# GSO/GRO super-packets (with offloads on, "loss 1%" would drop whole
# bursts and "rate" would be applied per super-packet).
set -euo pipefail
source "$(dirname "$0")/common.sh"

up() {
	ip netns add "$NS_SRV"
	ip netns add "$NS_CLI"
	ip link add "$IF_SRV" type veth peer name "$IF_CLI"
	ip link set "$IF_SRV" netns "$NS_SRV"
	ip link set "$IF_CLI" netns "$NS_CLI"
	ip -n "$NS_SRV" addr add "$IP_SRV/24" dev "$IF_SRV"
	ip -n "$NS_CLI" addr add "$IP_CLI/24" dev "$IF_CLI"
	for pair in "$NS_SRV:$IF_SRV" "$NS_CLI:$IF_CLI"; do
		ns=${pair%%:*} dev=${pair#*:}
		ip -n "$ns" link set lo up
		ip -n "$ns" link set "$dev" up
		ip netns exec "$ns" ethtool -K "$dev" tso off gso off gro off >/dev/null
	done
	ip netns exec "$NS_CLI" ping -c 3 -q "$IP_SRV"
}

down() {
	ip netns del "$NS_SRV" 2>/dev/null || true # removes the veth pair too
	ip netns del "$NS_CLI" 2>/dev/null || true
}

status() {
	for pair in "$NS_SRV:$IF_SRV" "$NS_CLI:$IF_CLI"; do
		ns=${pair%%:*} dev=${pair#*:}
		echo "== $ns"
		ip -n "$ns" -br addr show dev "$dev"
		ip netns exec "$ns" ethtool -k "$dev" | grep -E '^(tcp-segmentation|generic-segmentation|generic-receive)-offload'
		tc -n "$ns" qdisc show dev "$dev"
	done
}

need_root
case "${1:-}" in
up) up ;;
down) down ;;
status) status ;;
*) die "usage: sudo $0 up|down|status" ;;
esac
