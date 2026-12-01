#!/bin/sh
# 本地构建可分发的 CLI 产物；不包含需要 cgo 的回桥库。
set -eu
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="${OUT:-$ROOT/dist}"
mkdir -p "$OUT"
for os in linux darwin windows; do
  for arch in amd64 arm64; do
    ext=""
    [ "$os" = windows ] && ext=".exe"
    name="golang-anything_${os}_${arch}${ext}"
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$OUT/$name" .
    echo "built $name"
  done
done
( cd "$OUT" && shasum -a 256 golang-anything_* > SHA256SUMS )
echo "artifacts: $OUT"
