#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${APP_VERSION:-$(git -C "$ROOT_DIR" describe --tags --always --dirty)}"
# 用法：./scripts/package-macos.sh [arm64|amd64|universal]
# 不带参数时构建当前机器架构
ARCH="${1:-${GOARCH:-$(uname -m)}}"
APP_NAME="微信视频号下载器.app"
SOURCE_APP="$ROOT_DIR/build/bin/wx_channels_download.app"
APP_DIR="$ROOT_DIR/dist/$APP_NAME"
ARCHIVE="$ROOT_DIR/dist/wx_video_download_${VERSION}_macos_${ARCH}.zip"
WAILS_BIN="${WAILS_BIN:-wails}"

if ! command -v "$WAILS_BIN" >/dev/null 2>&1; then
  echo "未找到 wails 命令，请先执行：go install github.com/wailsapp/wails/v2/cmd/wails@v2.11.0" >&2
  exit 1
fi

cd "$ROOT_DIR"
mkdir -p "$ROOT_DIR/dist"
rm -rf "$SOURCE_APP" "$APP_DIR"

echo "正在构建 macOS/$ARCH 桌面应用..."
"$WAILS_BIN" build -platform "darwin/$ARCH"

if [ ! -d "$SOURCE_APP" ]; then
  echo "Wails 构建产物不存在：$SOURCE_APP" >&2
  exit 1
fi

ditto "$SOURCE_APP" "$APP_DIR"
echo "正在校验 ad-hoc 签名..."
codesign --verify --deep --strict "$APP_DIR"
rm -f "$ARCHIVE"
ditto -c -k --keepParent "$APP_DIR" "$ARCHIVE"

echo "打包完成：$ARCHIVE"
echo "应用包：$APP_DIR"
