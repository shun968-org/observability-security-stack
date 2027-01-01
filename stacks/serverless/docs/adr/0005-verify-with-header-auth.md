# ADR-0005: 検証用の認証は X-User-Email ヘッダと AUTH_DEFAULT_EMAIL にする

- ステータス: 採用
- 日付: 2027-01-01
- 関連: observability-security-stack の ADR-0010、ADR-0013(メインの構成)、[ADR-0001](0001-use-lambda-and-dsql.md)、[ADR-0002](0002-serve-frontend-from-s3-and-cloudfront.md)、[design.md](../design.md)(要件が緩い構成)

## コンテキスト

メインの構成では、ALB の OIDC 認証(Google)が付ける `x-amzn-oidc-data` を API が検証し、
email からロールとグループを引いて認可した(observability-security-stack の ADR-0010、ADR-0013)。
この構成には ALB がなく、API は Lambda の Function URL で動く(ADR-0001)。
Function URL は IAM 認証で CloudFront の OAC からだけ呼べるが、利用者を Google で認証する仕組みは持たない。

この構成の目的は、監視と脅威検知の仕組みを検証することである(design.md の「検証項目」)。
利用者の認証そのものは検証の対象ではない。

| 案 | 判定 | 理由 |
| --- | --- | --- |
| 検証用のヘッダと既定の email | 採用 | 実装が最小で、ロールとグループの認可をそのまま検証できる |
| Cognito のユーザプールと Hosted UI | 外す | 利用者の管理とログイン画面の実装が増える。検証項目にない |
| API Gateway の JWT オーソライザー | 外す | Function URL の OAC を使う決定(ADR-0002)と部品が重複する |
| 認証なし(全員 admin) | 外す | ロールごとの認可を検証できない |

## 決定

**検証用に、`X-User-Email` ヘッダの email をユーザとして扱い、ヘッダがないときは環境変数 `AUTH_DEFAULT_EMAIL` の email を使う。**

- `internal/auth` のミドルウェアは、`X-User-Email` ヘッダ(小文字にそろえる)を読み、
  なければ `AUTH_DEFAULT_EMAIL` を使う。どちらもなければ 401 にする。
- 認可(ルートごとの必要ロールと、ユーザ管理のルール)はメインの構成と同じものを使う。
- Terraform は `AUTH_DEFAULT_EMAIL` に `initial_admin_email` を渡す。ブラウザからはヘッダを付けずに呼べるので、
  フロントエンドにログイン画面を置かない。ログアウトのリンクも置かない。
- この方式は検証用であり、本番で使う前提にしない。本番では署名を検証できる認証
  (Cognito や ALB の OIDC など)に置き換える。

## 結果

- ロールとグループの認可を、メインの構成と同じコードで検証できる。
- **誰でも任意の email になりすませる。** CloudFront の URL に届く利用者は `X-User-Email` を変えて
  任意のユーザとして API を呼べる。検証の範囲の外に公開しない。
- 既定の email を変えるときは `initial_admin_email` を変えて `apply` する。
- 参考:[AWS Lambda の Function URL](https://docs.aws.amazon.com/lambda/latest/dg/urls-configuration.html)、
  [Lambda の Function URL のオリジンに OAC を付ける](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/private-content-restricting-access-to-lambda.html)
