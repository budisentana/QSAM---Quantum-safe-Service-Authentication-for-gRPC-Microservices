#!/usr/bin/env bash
# Add one feature at a time and time the `executable` proof, to find
# which part of the model drives the state-space blowup.
set -u
export PATH="$HOME/bin:$PATH"
cd "$(dirname "$0")/.."
MEM=${MEM:-3G}
TMO=${TMO:-240}
OUT=formal/ladder-out.txt
: > "$OUT"
CAP=()
systemd-run --user --scope -q -p MemoryMax="$MEM" -p MemorySwapMax=0 true 2>/dev/null \
  && CAP=(systemd-run --user --scope -q -p MemoryMax="$MEM" -p MemorySwapMax=0)
echo "cap=$MEM timeout=${TMO}s"
run() {
  local label="$1"; shift
  printf '%-34s ' "$label"
  local s=$(date +%s)
  { echo "=== $label $*"; "${CAP[@]}" timeout "$TMO" tamarin-prover "$@" --prove formal/qsam-ladder.spthy 2>&1; } >> "$OUT"
  local rc=$? d=$(( $(date +%s) - s ))
  local line=$(grep -E '^ +executable \(' "$OUT" | tail -1 | sed 's/^ *//')
  case $rc in
    124) echo "${d}s  TIMEOUT" ;;
    137) echo "${d}s  OUT OF MEMORY" ;;
    *)   echo "${d}s  ${line:-rc=$rc}" ;;
  esac
}
run "base"                     
run "+advtls"                  -D=ADVTLS
run "+advtls+reveal"           -D=ADVTLS -D=REVEAL
run "+advtls+reveal+forge"     -D=ADVTLS -D=REVEAL -D=FORGE
run "+advtls+reveal+forge+rpc" -D=ADVTLS -D=REVEAL -D=FORGE -D=RPC
echo "full output: $OUT"
