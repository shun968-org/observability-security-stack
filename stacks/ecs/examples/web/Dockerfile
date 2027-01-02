# React の SPA をビルドし、nginx で配るマルチステージのイメージ。

FROM node:26-alpine AS build
WORKDIR /app

# 依存を先に入れてレイヤーを分ける。
COPY package.json package-lock.json ./
RUN npm ci

COPY . .
RUN npm run build

FROM nginx:1.31-alpine
# 8080 番で待ち受け、SPA のフォールバックと /healthz を返す設定。
# イメージの entrypoint が起動時に環境変数を埋めて /etc/nginx/conf.d/default.conf に書き出す。
COPY nginx.conf /etc/nginx/templates/default.conf.template
COPY --from=build /app/dist /usr/share/nginx/html
# ログアウトの確認と、ログアウト後の画面。認証なしで返すので SPA とは別に置く。
COPY auth-pages /usr/share/nginx/auth-pages

# ログアウトで消す Cookie の名前。ALB のリスナーの session_cookie_name に合わせる(既定は ALB の既定値)。
ENV AUTH_SESSION_COOKIE_NAME=AWSELBAuthSessionCookie
# 置き換えるのは AUTH_ で始まる環境変数だけにする。
ENV NGINX_ENVSUBST_FILTER=^AUTH_

EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s \
  CMD wget -qO- http://127.0.0.1:8080/healthz > /dev/null || exit 1
