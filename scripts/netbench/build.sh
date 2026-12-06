#!/usr/bin/env bash
# Build the benchmark binary, the test binaries qsam5.sh runs and a fresh
# fixture into build/. No sudo.
set -euo pipefail
source "$(dirname "$0")/common.sh"
cd "$REPO"
mkdir -p build
GOTOOLCHAIN=auto go build -o "$BIN" ./experiments/cmd/qsambench
GOTOOLCHAIN=auto go test -c -o build/micro.test ./experiments/micro
GOTOOLCHAIN=auto go test -c -o build/bench.test ./experiments/bench
GOTOOLCHAIN=auto go version >build/go-version.txt
"$BIN" -gen-fixture "$FIXTURE"
echo "built $BIN, build/micro.test, build/bench.test and $FIXTURE"
