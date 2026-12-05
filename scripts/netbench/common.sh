# Shared settings for the netbench scripts. Sourced, not run.
#
# Topology: two network namespaces joined by a veth pair.
#   qsam-srv: veth-qs 10.77.0.1/24  (server process)
#   qsam-cli: veth-qc 10.77.0.2/24  (client process)
# Override any of these in the environment.

REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
NS_SRV=${NS_SRV:-qsam-srv}
NS_CLI=${NS_CLI:-qsam-cli}
IF_SRV=${IF_SRV:-veth-qs}
IF_CLI=${IF_CLI:-veth-qc}
IP_SRV=${IP_SRV:-10.77.0.1}
IP_CLI=${IP_CLI:-10.77.0.2}
# Disjoint physical cores (i3-12100: core N = cpus 2N and 2N+1). Cores 0
# and 3 are left to the OS.
SERVER_CPUS=${SERVER_CPUS:-2,3}
CLIENT_CPUS=${CLIENT_CPUS:-4,5}
BIN=${BIN:-$REPO/build/qsambench}
FIXTURE=${FIXTURE:-$REPO/build/fixture.json}

die() { echo "$*" >&2; exit 1; }

need_root() {
	[ "$(id -u)" = 0 ] || die "run with sudo"
	[ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != root ] || die "run with sudo from your own account (SUDO_USER is not set)"
}

need_netns() {
	ip netns list | grep -qw "$NS_SRV" && ip netns list | grep -qw "$NS_CLI" ||
		die "namespaces missing: run sudo scripts/netbench/netns.sh up"
}

need_build() {
	[ -x "$BIN" ] && [ -f "$FIXTURE" ] || die "missing $BIN or $FIXTURE: run scripts/netbench/build.sh (no sudo)"
}

# ns_argv NS CPUS CMD...: set NS_ARGV to the command line that runs CMD
# in namespace NS as the invoking user, pinned to CPUS. Only `ip netns
# exec` needs root; the command itself runs unprivileged (ip, setpriv and
# taskset exec in turn, so the PID of a backgrounded NS_ARGV is the PID
# of CMD).
ns_argv() {
	local ns=$1 cpus=$2
	shift 2
	local home
	home=$(getent passwd "$SUDO_USER" | cut -d: -f6)
	NS_ARGV=(ip netns exec "$ns" setpriv --reuid="$SUDO_UID" --regid="$SUDO_GID" --init-groups
		env -i HOME="$home" PATH=/usr/local/bin:/usr/bin:/bin
		taskset -c "$cpus" "$@")
}

# in_ns NS CPUS CMD...: run CMD as ns_argv describes.
in_ns() {
	ns_argv "$@"
	"${NS_ARGV[@]}"
}

# as_user CMD...: run CMD as the invoking user (outside any namespace).
as_user() {
	setpriv --reuid="$SUDO_UID" --regid="$SUDO_GID" --init-groups "$@"
}

SERVER_PID=

# start_server LOG [WRAPPER...]: start the server in its namespace; stops
# on exit. WRAPPER, if given, is a command that execs its arguments (e.g.
# systemd-run --scope ... --), so SERVER_PID stays the server's PID.
# LOG must not be in a sticky world-writable directory such as /tmp:
# there fs.protected_regular stops root from opening a file another user
# owns. The file is created as the invoking user first, so it stays theirs.
start_server() {
	local log=$1
	shift
	as_user touch "$log"
	ns_argv "$NS_SRV" "$SERVER_CPUS" "$BIN" -role server -fixture "$FIXTURE" -listen "$IP_SRV"
	"$@" "${NS_ARGV[@]}" >"$log" 2>&1 &
	SERVER_PID=$!
	trap stop_server EXIT
}

stop_server() {
	if [ -n "$SERVER_PID" ] && kill -0 "$SERVER_PID" 2>/dev/null; then
		kill -INT "$SERVER_PID"
		wait "$SERVER_PID" || true
	fi
	SERVER_PID=
}

# run_client ARGS...: run the client in its namespace against the server.
run_client() {
	in_ns "$NS_CLI" "$CLIENT_CPUS" "$BIN" -role client -fixture "$FIXTURE" -server "$IP_SRV" "$@"
}
