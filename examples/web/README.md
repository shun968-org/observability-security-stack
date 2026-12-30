# Web フロントエンド

監視と脅威検知の構成の後ろで動く React の SPA である。ECS の Web サービス(nginx)で配る。
ALB の OIDC 認証(Google ログイン)の配下に置き、API は同じホストの `/api` 配下を呼ぶ。
ログイン画面は持たず、ログアウトは `/logout` へのリンクである。

## 画面

| 画面 | API | 内容 |
| --- | --- | --- |
| ヘッダー | `GET /api/me` | ログイン中のユーザの email、ロール、所属グループとログアウトのリンク |
| 注文 | `GET /api/orders`、`POST /api/orders` | 注文の一覧。operator 以上は作成フォームを表示する |
| ユーザ管理 | `/api/users` 配下 | admin は全ユーザのロール変更、グループの追加・削除、ユーザの削除。manager は共有グループのユーザのロール変更(viewer / operator のみ)と除籍。viewer / operator は権限がない旨を表示する |

## ディレクトリ構成

```
examples/web/
├── Dockerfile        マルチステージのビルド(node:22-alpine)と配信(nginx:1.27-alpine)
├── nginx.conf        8080 番で待ち受け、SPA のフォールバックと /healthz、/api/ のプロキシ
├── index.html
├── package.json
├── tsconfig.json
├── vite.config.ts    開発サーバー(5173 番、/api を http://localhost:8080 にプロキシ)と vitest の設定
└── src/
    ├── api.ts        /api 配下の fetch ラッパーと型
    ├── App.tsx       ヘッダーとタブ(注文 / ユーザ管理)
    ├── main.tsx
    ├── styles.css
    ├── components/   Header、OrdersPage、UsersPage
    └── test/         MSW のテストサーバーとセットアップ
```

## 開発

```sh
npm install
npm run dev
```

`http://localhost:5173` で開く。`/api` は `http://localhost:8080` にプロキシする。
ローカル開発環境全体の手順は [docs/local-development.md](../../docs/local-development.md) を参照。

## テスト

```sh
npm test            # vitest(監視モード)
npm run test:coverage   # カバレッジ(lcov を coverage/ に出力)
```

テストは vitest + Testing Library + MSW で書き、AAA パターン(Arrange / Act / Assert)に分けている。
API は MSW でモックする。

## ビルドと nginx

```sh
npm run build       # tsc --noEmit と vite build(dist/ に出力)
docker build -t web .
```

イメージは nginx で 8080 番に `dist` を置き、`/healthz` で 200 を返す。
`/api/` は `http://api:8080` にプロキシする(ローカルの docker compose 用。本番では ALB が `/api/*` を直接 API に振り分ける)。
