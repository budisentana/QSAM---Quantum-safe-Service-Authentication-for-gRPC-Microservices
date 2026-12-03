#!/usr/bin/env bash
# Regenerates qsam/qsampb from proto/ with pinned tool versions. The tools
# are built into a temporary directory and removed afterwards; nothing is
# installed globally.
set -euo pipefail

BUF_VERSION=v1.75.0
PROTOC_GEN_GO_VERSION=v1.36.12
PROTOC_GEN_GO_GRPC_VERSION=v1.6.2

cd "$(dirname "$0")/.."
export GOTOOLCHAIN=auto
bin="$(mktemp -d)"
trap 'rm -rf "$bin"' EXIT

GOBIN="$bin" go install "github.com/bufbuild/buf/cmd/buf@${BUF_VERSION}"
GOBIN="$bin" go install "google.golang.org/protobuf/cmd/protoc-gen-go@${PROTOC_GEN_GO_VERSION}"
GOBIN="$bin" go install "google.golang.org/grpc/cmd/protoc-gen-go-grpc@${PROTOC_GEN_GO_GRPC_VERSION}"

PATH="$bin:$PATH" "$bin/buf" lint
PATH="$bin:$PATH" "$bin/buf" generate
