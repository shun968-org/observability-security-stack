#!/usr/bin/env bash
set -euo pipefail

# Web のイメージとローカルの疑似 ALB を起動し、/logout の応答(Set-Cookie、遷移先、キャッシュ、CSRF 対策)を検査する。
# AWS と Google には接続しない。ALB が Cookie を受け取ったあとの動きは、AWS 上で確かめる(ADR-0016)。
#
# 使い方: scripts/check-web-logout.sh (docker と curl が要る)

root="$(cd "$(dirname "$0")/.." && pwd)"
image="web-logout-check:$$"
web="web-logout-check-$$"
alb="alb-logout-check-$$"
origin="https://app.example.com"

# イメージの既定値ではなく、Terraform がリスナーに設定している名前で確かめる。
cookie="$(sed -nE 's/^ *session_cookie_name *= *"([^"]+)".*/\1/p' "$root/terraform/locals.tf")"
[[ -n "$cookie" ]] || { echo "NG: terraform/locals.tf から session_cookie_name を読めない" >&2; exit 1; }

cleanup() {
  docker rm -f "$web" "$alb" >/dev/null 2>&1 || true
  docker rmi "$image" >/dev/null 2>&1 || true
}
trap cleanup EXIT

failures=0
check() {
  local name="$1" expected="$2" actual="$3"
  if [[ "$expected" == "$actual" ]]; then
    echo "OK: $name"
  else
    printf 'NG: %s\n  期待: %s\n  実際: %s\n' "$name" "$expected" "$actual" >&2
    failures=$((failures + 1))
  fi
}

# 応答ヘッダだけを取り出す。Host は ALB が転送するときと同じく公開のドメインにする。
headers() { curl -sS -o /dev/null -D - -H 'Host: app.example.com' "$@" | tr -d '\r'; }
status() { sed -nE '1s/^HTTP[^ ]+ ([0-9]+).*/\1/p' <<<"$1"; }
field() { sed -nE "s/^$2: (.*)/\1/Ip" <<<"$1"; }

wait_for() {
  for _ in $(seq 30); do
    curl -fsS -o /dev/null "$1" 2>/dev/null && return 0
    sleep 1
  done
  echo "NG: $1 が応答しない" >&2
  docker logs "$web" >&2 || true
  docker logs "$alb" >&2 || true
  exit 1
}

docker build -q -t "$image" "$root/examples/web" >/dev/null
docker run -d --name "$web" -e AUTH_SESSION_COOKIE_NAME="$cookie" -p 127.0.0.1::8080 "$image" >/dev/null
base="http://$(docker port "$web" 8080/tcp | head -n 1)"
wait_for "$base/healthz"

echo "== 本番の Web: 自分のサイトからの POST /logout"
res="$(headers -X POST -H 'Sec-Fetch-Site: same-origin' -H "Origin: $origin" "$base/logout")"
check "303 を返す" "303" "$(status "$res")"
check "認証なしの画面へ相対パスで移す" "/signed-out" "$(field "$res" location)"
check "応答を保存させない" "no-store" "$(field "$res" cache-control)"
expected=""
for suffix in "" -0 -1 -2 -3; do
  expected+="$cookie$suffix=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT; Max-Age=0; Secure; HttpOnly"$'\n'
done
check "分割分を含む Cookie をすべて失効させる" "${expected%$'\n'}" "$(field "$res" set-cookie)"

echo "== 本番の Web: CSRF 対策"
res="$(headers -X POST -H "Origin: $origin" "$base/logout")"
check "Sec-Fetch-Site がなくても Origin が一致すれば通す" "303" "$(status "$res")"
deny() {
  local name="$1" res
  shift
  res="$(headers -X POST "$@" "$base/logout")"
  check "$name は 403" "403" "$(status "$res")"
  check "$name では Cookie を消さない" "" "$(field "$res" set-cookie)"
}
deny "別サイトからの POST" -H 'Sec-Fetch-Site: cross-site' -H 'Origin: https://evil.example.net'
deny "別のサブドメインからの POST" -H 'Sec-Fetch-Site: same-site' -H 'Origin: https://other.example.com'
deny "Origin だけが違う POST" -H 'Origin: https://app.example.com.evil.example.net'
deny "Origin が null の POST" -H 'Origin: null'
deny "送信元が分からない POST"

echo "== 本番の Web: GET と画面"
for path in /logout /signed-out; do
  res="$(headers "$base$path")"
  check "GET $path は 200" "200" "$(status "$res")"
  check "GET $path では Cookie を消さない" "" "$(field "$res" set-cookie)"
  check "GET $path を保存させない" "no-store" "$(field "$res" cache-control)"
  check "GET $path は HTML" "text/html; charset=utf-8" "$(field "$res" content-type)"
done
body="$(curl -sS "$base/logout")"
check "ローカル開発用の文言を返さない" "0" "$(grep -c 'AUTH_DEV_EMAIL\|ローカル開発' <<<"$body" || true)"
check "確認の画面は /logout へ POST する" "1" "$(grep -c '<form method="post" action="/logout">' <<<"$body" || true)"
check "内部のパスは外から開けない" "404" "$(status "$(headers "$base/internal/expire-session")")"
for path in / /orders; do
  check "SPA の入口($path)を保存させない" "no-store" "$(field "$(headers "$base$path")" cache-control)"
done

echo "== ローカルの疑似 ALB"
# 設定は compose.yaml の local-alb と同じものをマウントする。
docker run -d --name "$alb" -p 127.0.0.1::3000 \
  -v "$root/dev/local-alb/nginx-main.conf:/etc/nginx/nginx.conf:ro" \
  -v "$root/dev/local-alb/nginx.conf:/etc/nginx/conf.d/default.conf:ro" \
  -v "$root/dev/local-alb:/usr/share/nginx/html:ro" \
  nginx:1.27-alpine >/dev/null
local_base="http://$(docker port "$alb" 3000/tcp | head -n 1)"
wait_for "$local_base/healthz"
for method in GET POST; do
  res="$(headers -X "$method" "$local_base/logout")"
  check "$method /logout は 302" "302" "$(status "$res")"
  check "$method /logout は /dev/login へ移す" "/dev/login" "$(field "$res" location | sed -E 's#^https?://[^/]+##')"
  check "$method /logout は oauth2-proxy の Cookie を消す" \
    "_oauth2_proxy=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax" "$(field "$res" set-cookie)"
done

if [[ "$failures" -gt 0 ]]; then
  echo "NG: $failures 件の検査に失敗した" >&2
  exit 1
fi
echo "OK: ログアウトの検査をすべて通過した"
