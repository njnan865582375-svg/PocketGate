#!/bin/bash
# 编译 PocketGate。注意：不能把产物放在 /sdcard 上直接运行（该分区是 noexec）。
set -eu
cd "$(dirname "$0")"

OUT_DIR="${POCKETGATE_HOME:-$HOME/.pocketgate}"
mkdir -p "$OUT_DIR"

VERSION="$(grep -oE 'version = "[^"]+"' main.go | head -1 | cut -d'"' -f2)"
echo "编译 PocketGate v$VERSION (GOOS=$(go env GOOS) GOARCH=$(go env GOARCH))"

CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$OUT_DIR/pocketgate" .
chmod +x "$OUT_DIR/pocketgate"
ls -lh "$OUT_DIR/pocketgate"
echo "完成。启动: $OUT_DIR/pocketgate -c $OUT_DIR/config.json"
