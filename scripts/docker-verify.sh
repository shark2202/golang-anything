#!/bin/sh
# 在 Linux 容器内构建并运行独立验收；不挂载宿主二进制，避免架构混用。
set -eu
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
IMAGE="${IMAGE:-golang-anything-verify:linux}"
# 参考检出：默认是仓库的父目录；可用 RUST_ANYTHING_ROOT 指到任意一份干净的
# e38671a 副本（AI 对齐门禁读的就是它，路径本身不是基准）。
REF="${RUST_ANYTHING_ROOT:-$ROOT/..}"
# 复用已构建镜像；挂载宿主 module cache，容器内构建到 /tmp，避免网络与架构混用。
GOMODCACHE="$(go env GOMODCACHE)"
# bwrap 需要创建 user/pid/ipc namespace；Docker 默认的 seccomp/AppArmor 会拒绝，
# 不调起 A3 里的 --sandbox 测试。CI 的 Linux 是裸机，不受影响。
docker run --rm --privileged \
  -v "$ROOT:/src" \
  -v "$GOMODCACHE:/go/pkg/mod:ro" \
  -v "$REF:/rust-anything:ro" \
  -e RUST_ANYTHING_ROOT=/rust-anything \
  "$IMAGE" \
  sh -c 'cd /src && GOCACHE=/tmp/gocache go build -o /tmp/golang-anything . && GOLANG_ANYTHING_BIN=/tmp/golang-anything python3 scripts/verify_acceptance.py; GOLANG_ANYTHING_BIN=/tmp/golang-anything python3 scripts/verify_substitutability.py'
