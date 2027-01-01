#!/usr/bin/env bash
set -euo pipefail

# API の Lambda のパッケージ(zip)を作る。
#
# 手元に Go のツールチェーンがないため、Docker の golang イメージでビルドする。
# provided.al2023 の Lambda は bootstrap という名前のバイナリを起動する。
# arm64 向けに静的リンクのバイナリを作り、zip にまとめる。
# Collector の設定(collector.yaml)は Terraform が S3 に置くため、zip には入れない(ADR-0004)。
#
# 使い方: scripts/build-lambda.sh  (リポジトリのルートで実行する)
# 出力: examples/otel-go/dist/orders-api.zip

root="$(cd "$(dirname "$0")/.." && pwd)"
src="$root/examples/otel-go"
out="$src/dist"

mkdir -p "$out"

docker run --rm \
  -v "$src":/src -w /src \
  -v go-mod-cache:/go/pkg/mod \
  -e CGO_ENABLED=0 -e GOOS=linux -e GOARCH=arm64 \
  golang:1.27-bookworm \
  go build -tags lambda.norpc -trimpath -ldflags="-s -w" -o dist/bootstrap ./cmd/lambda

rm -f "$out/orders-api.zip"
(cd "$out" && zip -q -X orders-api.zip bootstrap)
rm -f "$out/bootstrap"

echo "OK: $out/orders-api.zip"
