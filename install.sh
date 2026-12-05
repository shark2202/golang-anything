#!/bin/sh
# 安装 golang-anything CLI（Linux / macOS）。
#
#   curl -fsSL https://raw.githubusercontent.com/shark2202/golang-anything/main/install.sh | sh
#
# 默认装到 $HOME/.local/bin；脚本从 GitHub Releases 下载对应平台的固定名产物，
# 并用同一 release 的 SHA256SUMS 校验。
set -eu

REPO="${GOLANG_ANYTHING_REPO:-shark2202/golang-anything}"
VERSION="${GOLANG_ANYTHING_VERSION:-latest}"
DIR="${GOLANG_ANYTHING_INSTALL_DIR:-$HOME/.local/bin}"
BASE="${GOLANG_ANYTHING_BASE_URL:-https://github.com/$REPO}"
DRY=0

usage() {
	cat <<'EOF'
用法: install.sh [--version VERSION] [--dir DIR] [--dry-run]

  --version VERSION  要安装的 release（默认 latest；可写 v0.18.0 或 0.18.0）
  --dir DIR          安装目录（默认 $HOME/.local/bin）
  --dry-run          只打印下载地址和目标路径
  -h, --help         显示本帮助

环境变量: GOLANG_ANYTHING_REPO, GOLANG_ANYTHING_VERSION,
          GOLANG_ANYTHING_INSTALL_DIR, GOLANG_ANYTHING_BASE_URL
EOF
}

need() {
	if ! command -v "$1" >/dev/null 2>&1; then
		echo "缺少命令: $1" >&2
		exit 1
	fi
}

fetch() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL "$1" -o "$2"
	elif command -v wget >/dev/null 2>&1; then
		wget -q "$1" -O "$2"
	else
		echo "需要 curl 或 wget 下载 release" >&2
		exit 1
	fi
}

while [ $# -gt 0 ]; do
	case "$1" in
	--version)
		[ $# -ge 2 ] || { echo "--version 需要一个值" >&2; exit 2; }
		VERSION="$2"
		shift 2
		;;
	--dir)
		[ $# -ge 2 ] || { echo "--dir 需要一个值" >&2; exit 2; }
		DIR="$2"
		shift 2
		;;
	--dry-run)
		DRY=1
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		echo "未知参数: $1" >&2
		usage >&2
		exit 2
		;;
	esac
done

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
linux) ;;
darwin) ;;
*)
	echo "不支持的平台: $os（Windows 请从 Releases 手动下载 zip）" >&2
	exit 1
	;;
esac

machine=$(uname -m)
case "$machine" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*)
	echo "不支持的架构: $machine" >&2
	exit 1
	;;
esac

asset="golang-anything_${os}_${arch}.tar.gz"
if [ "$VERSION" = "latest" ]; then
	asset_url="$BASE/releases/latest/download/$asset"
	sums_url="$BASE/releases/latest/download/SHA256SUMS"
else
	case "$VERSION" in
	v*) ;;
	*) VERSION="v$VERSION" ;;
	esac
	asset_url="$BASE/releases/download/$VERSION/$asset"
	sums_url="$BASE/releases/download/$VERSION/SHA256SUMS"
fi

if [ "$DRY" = 1 ]; then
	printf '下载  %s\n校验  %s\n安装  %s/golang-anything\n' \
		"$asset_url" "$sums_url" "$DIR"
	exit 0
fi

need tar
need uname
if ! command -v sha256sum >/dev/null 2>&1 && ! command -v shasum >/dev/null 2>&1; then
	echo "需要 sha256sum 或 shasum 校验下载" >&2
	exit 1
fi

tmp=$(mktemp -d "${TMPDIR:-/tmp}/golang-anything.XXXXXX")
trap 'rm -rf "$tmp"' EXIT INT TERM

echo "下载 $asset_url"
fetch "$asset_url" "$tmp/$asset"
echo "下载 SHA256SUMS"
fetch "$sums_url" "$tmp/SHA256SUMS"

awk -v want="$asset" '$NF == want { print }' "$tmp/SHA256SUMS" >"$tmp/one.sum"
if [ ! -s "$tmp/one.sum" ]; then
	echo "SHA256SUMS 里没有 $asset；release 可能还不完整" >&2
	exit 1
fi
(cd "$tmp" && {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum -c one.sum
	else
		shasum -a 256 -c one.sum
	fi
})

tar -xzf "$tmp/$asset" -C "$tmp"
bin=$(find "$tmp" -type f -name golang-anything | head -n 1)
if [ -z "$bin" ]; then
	echo "$asset 里没有 golang-anything 可执行文件" >&2
	exit 1
fi

mkdir -p "$DIR"
cp "$bin" "$DIR/golang-anything"
chmod 0755 "$DIR/golang-anything"

"$DIR/golang-anything" --version
echo "已安装 $DIR/golang-anything"
case ":$PATH:" in
*":$DIR:"*) ;;
*) echo "提示: 把 $DIR 加入 PATH（例如 export PATH=\"$DIR:\$PATH\"）" >&2 ;;
esac
