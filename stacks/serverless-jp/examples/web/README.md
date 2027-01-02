# Web フロントエンド

React + Vite の SPA である。ビルドした静的ファイルを非公開の S3 に置き、API Gateway と静的配信の Lambda から配る(ADR-0006)。
API は同じホスト名の `/api/*` を呼ぶので、CORS は要らない。

- **ログイン**: 自作の画面から、東京の Cognito(`cognito-idp.ap-northeast-1.amazonaws.com`)に SRP でサインインする(ADR-0012)。SDK は AWS 公式の `amazon-cognito-identity-js` を使う。パスワードはどこにも送らない。
- **トークン**: `sessionStorage` に置き、タブを閉じたら消える。API には ID トークンを `Authorization` ヘッダで送る。期限が近づくと SDK が更新する。
- **ルーティング**: URL のハッシュ(`#orders` / `#users`)でタブを切り替える。サーバーは存在しないパスに `index.html` を返さず 404 にする(ADR-0013)。
- **CSP**: 静的配信の Lambda が `script-src 'self'`、`style-src 'self'` などを付ける。インラインのスクリプトやスタイル、外部の CDN は動かない。

## 画面

| 画面 | API | 内容 |
| --- | --- | --- |
| ログイン | Cognito | メールアドレスとパスワードでのログイン。初回は仮パスワードから新しいパスワードに変える |
| ヘッダー | `GET /api/me` | ログイン中のユーザの email、ロール、所属グループ、ログアウト |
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
    │   └── client.ts      /api 配下の fetch ラッパー(ID トークンの付与を含む)と共通の型・エラー
    ├── features/          画面ごとのまとまり(画面、API 呼び出し、テスト)
    │   ├── auth/          ログイン画面(LoginPage)、Cognito のセッション(session)、/api/me の取得(useMe)
    │   ├── orders/        注文画面(OrdersPage)と注文の API 呼び出し
    │   └── users/         ユーザ管理画面(UsersPage)とユーザ管理の API 呼び出し
    ├── components/        複数の画面で使う部品(Header、ErrorNotice、再ログインの ReloginContext)
    ├── App.tsx            ログイン画面と業務の画面の切り替え、ヘッダー、タブ(注文 / ユーザ管理)
    ├── main.tsx           Cognito の設定を読み、セッションを API クライアントにつなぐ
    ├── styles.css
    └── test/              MSW のテストサーバー、偽のセッション、セットアップ
```

業務ごとの API 呼び出しは `features/<業務>/api.ts` に置き、`api/client.ts` は通信の共通部分だけを持つ。

依存の向きは `scripts/check-web-layering.sh` が検査する。feature 同士、`api/` から `features/` への import はできない。

## 開発

```sh
npm ci
VITE_COGNITO_USER_POOL_ID=<ユーザープールの ID> VITE_COGNITO_CLIENT_ID=<クライアントの ID> npm run dev
```

`http://localhost:5173` で開く。`/api` は `http://localhost:8080` にプロキシする。
`cmd/api` は Lambda のイベントだけを受け付けるので、8080 番で待つ API は用意していない。画面の動きはテスト(MSW のモック)で確かめる。

## ビルドと配置

`terraform apply` のあとに、`stacks/serverless-jp` で次を実行する。Cognito の ID は Terraform の output から読む。

```sh
scripts/deploy-web.sh
```

静的配信は「サイズ × 回数」で費用が決まるので、`scripts/check-web-size.sh` が 1 ファイル 1 MB 以下、平均 100 KB 以下(gzip 後)を検査する。

## テスト

```sh
npm test            # vitest(監視モード)
npm run test:coverage   # カバレッジ(lcov を coverage/ に出力)
```

テストは vitest + Testing Library + MSW で書き、AAA パターン(Arrange / Act / Assert)に分けている。
API は MSW でモックする。
