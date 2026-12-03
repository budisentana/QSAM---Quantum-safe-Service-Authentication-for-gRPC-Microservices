#!/usr/bin/env bash
# Build the benchmark binary and a fresh fixture into build/. No sudo.
set -euo pipefail
source "$(dirname "$0")/common.sh"
cd "$REPO"
mkdir -p build
GOTOOLCHAIN=auto go build -o "$BIN" ./experiments/cmd/qsambench
"$BIN" -gen-fixture "$FIXTURE"
echo "built $BIN and $FIXTURE"
