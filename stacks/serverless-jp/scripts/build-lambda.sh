#!/usr/bin/env bash
set -euo pipefail

# Lambda のパッケージ(zip)を 4 つ作る(api、static、record-blocked、sync-ipset)。
#
# 手元に Go のツールチェーンがなくても済むように、Docker の golang イメージでビルドする。
# provided.al2023 の Lambda は bootstrap という名前のバイナリを起動する。
# arm64 向けに静的リンクのバイナリを作り、zip にまとめる。
# 同じソースからは同じ zip ができるように更新時刻をそろえ、変わっていない関数が
# terraform plan に差分として出ないようにする。
#
# 使い方: scripts/build-lambda.sh  (stacks/serverless-jp で実行する)
# 出力: examples/otel-go/dist/<関数の名前>.zip

root="$(cd "$(dirname "$0")/.." && pwd)"
src="$root/examples/otel-go"
out="$src/dist"
functions=(api static record-blocked sync-ipset)

rm -rf "$out"
# 依存とビルドのキャッシュ。2 回目からはダウンロードしない。
cache="${XDG_CACHE_HOME:-$HOME/.cache}/orders-api-build"
mkdir -p "$out" "$cache"

# 出力の所有者を自分にするため、自分のユーザで動かす。
docker run --rm --user "$(id -u):$(id -g)" \
  -v "$src":/src -w /src \
  -v "$cache":/cache \
  -e HOME=/tmp -e GOMODCACHE=/cache/mod -e GOCACHE=/cache/build -e GOFLAGS=-buildvcs=false \
  -e CGO_ENABLED=0 -e GOOS=linux -e GOARCH=arm64 \
  golang:1.27-bookworm \
  sh -ceu 'for f in "$@"; do go build -tags lambda.norpc -trimpath -ldflags="-s -w" -o "dist/$f/bootstrap" "./cmd/$f"; done' \
  sh "${functions[@]}"

for f in "${functions[@]}"; do
  touch -t 202601010000 "$out/$f/bootstrap"
  (cd "$out/$f" && TZ=UTC zip -q -X "../$f.zip" bootstrap)
  rm -r "${out:?}/$f"
  echo "OK: $out/$f.zip"
done
