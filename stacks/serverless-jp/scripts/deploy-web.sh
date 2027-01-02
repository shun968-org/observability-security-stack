#!/usr/bin/env bash
set -euo pipefail

# SPA をビルドし、フロントエンドの S3 バケットに置く。terraform apply のあとに実行する。
#
# Cognito の ID は Terraform の output から読み、ビルド時に埋め込む(どちらも秘密ではない)。
# 新しい index.html が古いファイルを、古い index.html が新しいファイルを指さないように、
# 「assets を足す → index.html を替える → 古いファイルを消す」の順に置く。
#
# 使い方: scripts/deploy-web.sh  (stacks/serverless-jp で実行する)

root="$(cd "$(dirname "$0")/.." && pwd)"
tf() { terraform -chdir="$root/terraform" output -raw "$1"; }

bucket="$(tf frontend_bucket_name)"
VITE_COGNITO_USER_POOL_ID="$(tf cognito_user_pool_id)"
VITE_COGNITO_CLIENT_ID="$(tf cognito_client_id)"
export VITE_COGNITO_USER_POOL_ID VITE_COGNITO_CLIENT_ID

cd "$root/examples/web"
npm ci --no-audit --no-fund
npm run build
"$root/scripts/check-web-size.sh"

aws s3 sync dist/ "s3://$bucket/" --exclude index.html --region ap-northeast-1
aws s3 cp dist/index.html "s3://$bucket/index.html" --region ap-northeast-1
aws s3 sync dist/ "s3://$bucket/" --delete --region ap-northeast-1

echo "OK: $(tf url)"
