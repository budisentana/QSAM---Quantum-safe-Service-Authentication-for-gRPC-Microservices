#!/usr/bin/env bash
# QSAM6: prove the lemmas one at a time, each inside a memory cap, and
# print a compact summary. Full output goes to formal/qsam-proof.txt.
#
#   bash formal/run.sh                      # every lemma, both theories
#   bash formal/run.sh handshake:executable # one lemma: theory:lemma
#   bash formal/run.sh rpc:channel_binding
#   MEM=3G TMO=600 bash formal/run.sh  # tighter cap, shorter timeout
#
# Tamarin can exhaust system memory; the cap makes it die cleanly
# instead of taking the desktop down. ulimit -v does not work here:
# the Haskell runtime reserves a large address space at startup.
set -u
export PATH="$HOME/bin:$PATH"
cd "$(dirname "$0")/.."

MEM=${MEM:-4G}          # cgroup guard: protects the desktop
TMO=${TMO:-1200}
# Tamarin proves in parallel by default and each worker holds its own
# share of the constraint system, so -N1 cuts peak memory by roughly the
# core count. -M makes the Haskell runtime report a heap overflow it can
# print, instead of being killed silently by the cgroup.
RTSOPTS=${RTSOPTS:-"-N1 -M3500M"}
read -r -a RTS <<< "+RTS $RTSOPTS -RTS"
OUT=formal/qsam-proof.txt
# theory:lemma pairs, cheapest first
DEFAULT="handshake:executable handshake:tls_exporter_binding handshake:secrecy_channel_key handshake:secrecy_channel_key_B handshake:injective_agreement_B_to_A handshake:forward_secrecy handshake:forward_secrecy_B bauth:executable_bauth bauth:executable_two_calls bauth:agreement_A_to_B bauth:channel_binding rpc:executable_rpc rpc:composition_session_exists rpc:key_secret rpc:channel_binding"
LEMMAS=${*:-$DEFAULT}

command -v tamarin-prover >/dev/null || {
  echo "tamarin-prover not on PATH (expected ~/bin/tamarin-prover)"; exit 1; }

CAP=()
if systemd-run --user --scope -q -p MemoryMax="$MEM" -p MemorySwapMax=0 true 2>/dev/null; then
  CAP=(systemd-run --user --scope -q -p MemoryMax="$MEM" -p MemorySwapMax=0)
  echo "memory cap: $MEM   rts: $RTSOPTS"
else
  echo "memory cap: NONE (systemd-run --user unavailable)   rts: $RTSOPTS"
fi

: > "$OUT"

# Wellformedness first. A "failed to derive" warning means a rule binds
# a variable by pattern matching that the prover cannot construct, and
# that alone can stop every proof from terminating.
for f in formal/qsam-handshake.spthy formal/qsam-rpc.spthy; do
  wf=$(tamarin-prover "$f" 2>&1 | sed -n '/WARNING: the following wellformedness/,/^\*\//p')
  if [ -n "$wf" ]; then
    echo "--- wellformedness: $(basename "$f") ---"; echo "$wf"; echo "---"
  else
    echo "wellformedness $(basename "$f"): clean"
  fi
done

for spec in $LEMMAS; do
  case "$spec" in
    *:*) th=${spec%%:*}; L=${spec#*:} ;;
    *)   th=handshake;  L=$spec ;;
  esac
  f=formal/qsam-$th.spthy
  printf '=== %-14s %-30s ' "$th" "$L"
  s=$(date +%s)
  tmp=$(mktemp)
  "${CAP[@]}" timeout "$TMO" tamarin-prover "${RTS[@]}" --prove="$L" "$f" > "$tmp" 2>&1
  rc=$?
  d=$(( $(date +%s) - s ))
  # only this run's summary, never an earlier one
  line=$(grep -E "^ +$L \(" "$tmp" | tail -1 | sed 's/^ *//')
  { echo "=== $L (rc=$rc, ${d}s)"; cat "$tmp"; } >> "$OUT"
  rm -f "$tmp"
  case $rc in
    124) echo "${d}s  TIMEOUT (${TMO}s)" ;;
    137) echo "${d}s  OUT OF MEMORY (${MEM})" ;;
    *) if [ -n "$line" ]; then echo "${d}s  ${line#*: }"
       else echo "${d}s  rc=$rc  (no summary -- see $OUT)"; fi ;;
  esac
done
echo
echo "full output: $OUT"
