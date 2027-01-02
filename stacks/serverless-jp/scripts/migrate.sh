#!/usr/bin/env bash
set -euo pipefail

# Aurora DSQL にスキーマを適用し、API の Lambda 用の DB ロールと最初の admin を用意する。
# terraform apply のあとに実行する。何度実行しても同じ結果になる。
#
# 手元の AWS の認証情報(dsql:DbConnectAdmin が要る)を、Docker の中のコマンドに環境変数で渡す。
#
# 使い方: INITIAL_ADMIN_EMAIL=<最初の admin の email> scripts/migrate.sh

: "${INITIAL_ADMIN_EMAIL:?最初の admin の email を INITIAL_ADMIN_EMAIL に入れる}"

root="$(cd "$(dirname "$0")/.." && pwd)"
tf() { terraform -chdir="$root/terraform" output -raw "$1"; }

DSQL_ENDPOINT="$(tf dsql_endpoint)"
LAMBDA_ROLE_ARN="$(tf api_lambda_role_arn)"
export INITIAL_ADMIN_EMAIL DSQL_ENDPOINT LAMBDA_ROLE_ARN

# プロファイルや SSO の認証情報も、一時的な環境変数の形にそろえる。
credentials="$(aws configure export-credentials --format env)"
eval "$credentials"

cache="${XDG_CACHE_HOME:-$HOME/.cache}/orders-api-build"
mkdir -p "$cache"

docker run --rm --user "$(id -u):$(id -g)" \
  -v "$root/examples/otel-go":/src:ro -w /src \
  -v "$cache":/cache \
  -e HOME=/tmp -e GOMODCACHE=/cache/mod -e GOCACHE=/cache/build -e GOFLAGS=-buildvcs=false \
  -e DSQL_ENDPOINT -e LAMBDA_ROLE_ARN -e INITIAL_ADMIN_EMAIL -e DSQL_REGION=ap-northeast-1 \
  -e AWS_REGION=ap-northeast-1 -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_SESSION_TOKEN \
  golang:1.27-bookworm go run ./cmd/migrate
