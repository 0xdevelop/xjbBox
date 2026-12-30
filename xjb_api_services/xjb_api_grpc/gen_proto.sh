#!/usr/bin/env bash
# 从 xjb_api_grpc_proto/*.proto 重新生成 xjb_api_grpc_protobuf/*.pb.go。
# 生成物内含带长度前缀的描述符，禁止手改或文本替换：改坏后引用方启动即 panic。
# 依赖：PATH 中有 protoc（当前生成物使用 37.0）。插件按下面的固定版本装到临时目录。
set -euo pipefail

PROTOC_GEN_GO_VERSION="v1.36.12"
PROTOC_GEN_GO_GRPC_VERSION="v1.6.2"
MODULE="github.com/0xdevelop/xjbBox"

GRPC_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${GRPC_DIR}/../.." && pwd)"
PLUGIN_DIR="$(mktemp -d)"
trap 'rm -rf "${PLUGIN_DIR}"' EXIT

GOBIN="${PLUGIN_DIR}" go install "google.golang.org/protobuf/cmd/protoc-gen-go@${PROTOC_GEN_GO_VERSION}"
GOBIN="${PLUGIN_DIR}" go install "google.golang.org/grpc/cmd/protoc-gen-go-grpc@${PROTOC_GEN_GO_GRPC_VERSION}"

PATH="${PLUGIN_DIR}:${PATH}" protoc \
  -I "${GRPC_DIR}/xjb_api_grpc_proto" \
  --go_out="${REPO_ROOT}" --go_opt=module="${MODULE}" \
  --go-grpc_out="${REPO_ROOT}" --go-grpc_opt=module="${MODULE}" \
  "${GRPC_DIR}"/xjb_api_grpc_proto/*.proto
