#!/usr/bin/env bash
# QSAM6 diagnostic ladder: find which part of the model is expensive.
# Each variant gets a memory cap and a wall-clock timeout.
set -u
export PATH="$HOME/bin:$PATH"
cd "$(dirname "$0")/.."
MEM=${MEM:-3G}
TMO=${TMO:-300}
OUT=formal/diag-out.txt
: > "$OUT"
CAP=()
systemd-run --user --scope -q -p MemoryMax="$MEM" -p MemorySwapMax=0 true 2>/dev/null \
  && CAP=(systemd-run --user --scope -q -p MemoryMax="$MEM" -p MemorySwapMax=0)
echo "cap=$MEM timeout=${TMO}s"
for f in formal/qsam-min.spthy formal/qsam-flat.spthy; do
  printf '%-26s ' "$(basename "$f")"
  s=$(date +%s)
  { echo "=== $f"; "${CAP[@]}" timeout "$TMO" tamarin-prover --prove "$f" 2>&1; } >> "$OUT"
  rc=$?
  d=$(( $(date +%s) - s ))
  line=$(grep -E '^ +executable \(' "$OUT" | tail -1 | sed 's/^ *//')
  case $rc in
    124) echo "${d}s  TIMEOUT" ;;
    137) echo "${d}s  OUT OF MEMORY" ;;
    *)   echo "${d}s  ${line:-rc=$rc}" ;;
  esac
done
echo "full output: $OUT"
