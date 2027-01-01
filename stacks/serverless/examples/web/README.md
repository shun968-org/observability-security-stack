# Web フロントエンド

React + Vite の SPA である。ビルドした静的ファイルを S3 に置き、CloudFront から OAC で配る(ADR-0002)。
API は同じ CloudFront のディストリビューションの `/api/*`(Lambda の Function URL)を呼ぶ。
フロントエンドと API が同じホスト名になるので、CORS は要らない。
serverless 構成にはログイン画面がない(API は検証用に `X-User-Email` か `AUTH_DEFAULT_EMAIL` で認証する。ADR-0005)。

CloudFront の OAC を Lambda の Function URL に使うとき、POST と PUT(本文を送るメソッド)では
本文の SHA-256 を `x-amz-content-sha256` ヘッダに付ける必要がある(ADR-0002 の R2)。
`src/api/client.ts` の `request` が、POST / PUT / PATCH のときだけ本文(なければ空文字)の
SHA-256 を計算してヘッダに付ける。

SPA は URL のハッシュ(`#orders` / `#users`)でタブを切り替えるため、サーバー側のパスごとの
フォールバック(`/index.html` を返す設定)は置かない(ADR-0006)。

## 画面

| 画面 | API | 内容 |
| --- | --- | --- |
| ヘッダー | `GET /api/me` | ログイン中のユーザの email、ロール、所属グループ |
| 注文 | `GET /api/orders`、`POST /api/orders` | 注文の一覧。operator 以上は作成フォームを表示する |
| ユーザ管理 | `/api/users` 配下 | admin は全ユーザのロール変更、グループの追加・削除、ユーザの削除。manager は共有グループのユーザのロール変更(viewer / operator のみ)と除籍。viewer / operator は権限がない旨を表示する |

## ディレクトリ構成

```
examples/web/
├── index.html
├── package.json
├── tsconfig.json
├── vite.config.ts    開発サーバー(5173 番、/api を http://localhost:8080 にプロキシ)と vitest の設定
└── src/
    ├── api/
    │   └── client.ts      /api 配下の fetch ラッパー(本文の SHA-256 のヘッダ付与を含む)と共通の型・エラー
    ├── features/          画面ごとのまとまり(画面、API 呼び出し、テスト)
    │   ├── auth/          /api/me の取得(getMe)と、focus で取り直す useMe フック
    │   ├── orders/        注文画面(OrdersPage)と注文の API 呼び出し
    │   └── users/         ユーザ管理画面(UsersPage)とユーザ管理の API 呼び出し
    ├── components/        複数の画面で使う部品(Header、ErrorNotice)
    ├── App.tsx            ヘッダーとタブ(注文 / ユーザ管理)
    ├── main.tsx
    ├── styles.css
    └── test/              MSW のテストサーバーとセットアップ
```

業務ごとの API 呼び出しは `features/<業務>/api.ts` に置き、`api/client.ts` は通信の共通部分だけを持つ。

## 開発

```sh
npm install
npm run dev
```

`http://localhost:5173` で開く。`/api` は `http://localhost:8080` にプロキシする
(ローカルでは `DSQL_ENDPOINT` を空にしてメモリの保存先で動かす API を、Docker で起動する)。

## ビルドと配置

```sh
npm ci
npm run build
aws s3 sync dist/ "s3://$(terraform -chdir=../../terraform output -raw frontend_bucket_name)/" --delete
```

CloudFront のキャッシュ(`Managed-CachingOptimized`)に残る場合は、ディストリビューションの
無効化(`aws cloudfront create-invalidation`)を行う。

## テスト

```sh
npm test            # vitest(監視モード)
npm run test:coverage   # カバレッジ(lcov を coverage/ に出力)
```

テストは vitest + Testing Library + MSW で書き、AAA パターン(Arrange / Act / Assert)に分けている。
API は MSW でモックする。
