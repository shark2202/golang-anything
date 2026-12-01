#!/bin/sh
# 在 Linux 容器内构建并运行独立验收；不挂载宿主二进制，避免架构混用。
set -eu
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
IMAGE="${IMAGE:-golang-anything-verify:linux}"
# 复用已构建镜像；挂载宿主 module cache，容器内构建到 /tmp，避免网络与架构混用。
GOMODCACHE="$(go env GOMODCACHE)"
docker run --rm \
  -v "$ROOT:/src" \
  -v "$GOMODCACHE:/go/pkg/mod:ro" \
  -v "$ROOT/..:/rust-anything:ro" \
  -e RUST_ANYTHING_ROOT=/rust-anything \
  "$IMAGE" \
  sh -c 'cd /src && GOCACHE=/tmp/gocache go build -o /tmp/golang-anything . && GOLANG_ANYTHING_BIN=/tmp/golang-anything python3 scripts/verify_acceptance.py; GOLANG_ANYTHING_BIN=/tmp/golang-anything python3 scripts/verify_substitutability.py'
