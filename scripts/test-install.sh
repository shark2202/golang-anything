#!/bin/sh
# 用本地伪造的 release 测试 install.sh（不联网）：
#   1. 正确 SHA256SUMS -> 安装成功并打印版本；
#   2. 篡改的 SHA256SUMS -> 拒绝安装。
set -eu

ROOT=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/golang-anything-install.XXXXXX")
trap 'rm -rf "$tmp"' EXIT INT TERM

if ! command -v curl >/dev/null 2>&1; then
	echo "SKIP: 需要 curl 以 file:// 读取本地 release" >&2
	exit 0
fi

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
linux | darwin) ;;
*)
	echo "SKIP: install.sh 只在 Linux/macOS 上测试，当前 $os" >&2
	exit 0
	;;
esac
machine=$(uname -m)
case "$machine" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*)
	echo "SKIP: 不测试的架构 $machine" >&2
	exit 0
	;;
esac

name="golang-anything_${os}_${arch}.tar.gz"
release="$tmp/releases/download/v0.0.0-test"
mkdir -p "$release" "$tmp/build"

(cd "$ROOT" && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o "$tmp/build/golang-anything" .)
tar -czf "$release/$name" -C "$tmp/build" golang-anything
if command -v sha256sum >/dev/null 2>&1; then
	(cd "$release" && sha256sum "$name" >SHA256SUMS)
else
	(cd "$release" && shasum -a 256 "$name" >SHA256SUMS)
fi

echo "== 正常安装 =="
GOLANG_ANYTHING_BASE_URL="file://$tmp" sh "$ROOT/install.sh" \
	--version v0.0.0-test --dir "$tmp/bin" >"$tmp/install.log"
"$tmp/bin/golang-anything" --version | grep -q '^golang-anything ' || {
	echo "安装后的二进制没有报告版本：" >&2
	cat "$tmp/install.log" >&2
	exit 1
}

echo "== 篡改的 SHA256SUMS 必须被拒绝 =="
bad="$tmp/releases/download/v0.0.0-bad"
mkdir -p "$bad"
cp "$release/$name" "$bad/$name"
{
	echo "0000000000000000000000000000000000000000000000000000000000000000  $name"
} >"$bad/SHA256SUMS"
if GOLANG_ANYTHING_BASE_URL="file://$tmp" sh "$ROOT/install.sh" \
	--version v0.0.0-bad --dir "$tmp/badbin" >"$tmp/bad.log" 2>&1; then
	echo "篡改的校验和没有被拒绝" >&2
	cat "$tmp/bad.log" >&2
	exit 1
fi
[ ! -e "$tmp/badbin/golang-anything" ] || {
	echo "校验失败后仍写入了二进制" >&2
	exit 1
}

echo "install.sh: OK"
