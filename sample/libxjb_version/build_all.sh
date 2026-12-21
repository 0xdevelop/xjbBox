#!/bin/bash

# 交叉编译 libxjb 版本示例，覆盖库提供的全部桌面平台。
# 产物落到仓库 tmp/，不进版本库。android 和 iOS 的库需要 NDK 与 SDK，不在这里编。

set -e

root=$(cd "$(dirname "$0")/../.." && pwd)
out="${root}/tmp/libxjb_sample"
mkdir -p "${out}"

musl="$(brew --prefix musl-cross)/bin"
mingw="$(brew --prefix mingw-w64)/bin"

build() {
    echo "-- $1"
    GOOS=$2 GOARCH=$3 CGO_ENABLED=1 CC=$4 go build -o "${out}/$5" .
}

cd "${root}/sample/libxjb_version"

build darwin-arm64 darwin arm64 cc xjb_version_darwin_arm64
build darwin-amd64 darwin amd64 cc xjb_version_darwin_amd64
build linux-amd64 linux amd64 "${musl}/x86_64-linux-musl-gcc" xjb_version_linux_amd64
build linux-arm64 linux arm64 "${musl}/aarch64-linux-musl-gcc" xjb_version_linux_arm64
build windows-amd64 windows amd64 "${mingw}/x86_64-w64-mingw32-gcc" xjb_version_windows_amd64.exe

echo
echo "产物在 ${out}"
echo "本机直接运行对应产物，输出应为 v0.0.91。"
echo "darwin amd64 在 arm64 机器上需要 Rosetta：arch -x86_64 ${out}/xjb_version_darwin_amd64"
echo "linux 与 windows 的产物拿到对应系统上运行。"
