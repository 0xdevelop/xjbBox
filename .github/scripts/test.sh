#!/usr/bin/env bash
# 测试当前平台，Mac 上连同 Intel 版。用法：bash .github/scripts/test.sh
set -euo pipefail
cd "$(dirname "$0")/../.."

[[ $(go env GOOS) != linux ]] || go vet ./...
go test ./...

[[ $(go env GOOS) == darwin ]] || exit 0
export CGO_ENABLED=1 GOARCH=amd64
if arch -x86_64 /usr/bin/true 2>/dev/null; then
    go test ./...
else
    echo '::warning::这台机器没有 Rosetta，Intel 版只编译链接，不运行'
    go test -exec /usr/bin/true ./...
fi
