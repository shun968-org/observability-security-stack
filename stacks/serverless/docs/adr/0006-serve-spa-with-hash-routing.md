# ADR-0006: SPA はハッシュルーティングで配信し、CloudFront のパスごとのフォールバックを置かない

- ステータス: 採用
- 日付: 2027-01-01
- 関連: [ADR-0002](0002-serve-frontend-from-s3-and-cloudfront.md)、[design.md](../design.md)(要件が緩い構成)

## コンテキスト

フロントエンドは React の SPA で、S3 の静的ファイルを CloudFront から OAC で配る(ADR-0002)。
SPA を配るときは、`/orders` のような画面のパスを直接開いても `index.html` を返すように、
S3 の 403 / 404 を `index.html`(200)に書き換えるフォールバックを置くことが多い。

このアプリは画面を URL のハッシュ(`#orders` / `#users`)で切り替えており、
サーバーに届くパスは `/` だけである。`/api/*` は Lambda の Function URL に振り分ける。

| 案 | 判定 | 理由 |
| --- | --- | --- |
| ハッシュルーティングで、フォールバックを置かない | 採用 | サーバーに届くパスが `/` だけなので、フォールバックが要らない |
| CloudFront のカスタムエラー応答で 403 / 404 を `index.html` にする | 外す | ディストリビューション全体に効くため、`/api/*` の 403(未登録・権限なし)まで `index.html` に化ける |
| CloudFront Functions でパスを見て書き換える | 外す | 部品と設定が増える。画面のパスを URL に持つ要件がない |

## 決定

**SPA はハッシュルーティング(`#orders` / `#users`)のまま配信し、CloudFront のカスタムエラー応答や関数によるパスごとのフォールバックは置かない。**

- CloudFront のデフォルトのオリジン(S3)には `default_root_object = "index.html"` を置く。
- `/api/*` の 403 / 404 は、そのまま API の応答として利用者に返す。
- セキュリティヘッダーは CloudFront のレスポンスヘッダーポリシーで付ける
  (HSTS、`X-Content-Type-Options`、`X-Frame-Options`、`Referrer-Policy`)。

## 結果

- CloudFront の設定が単純になり、API の 403 / 404 が SPA の HTML に化ける問題を避けられる。
- 画面のパスを URL に持つ(`/orders` を直接開く)機能は、将来 CloudFront Functions などを足すまで使えない。
- 参考:[CloudFront のデフォルトルートオブジェクト](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/DefaultRootObject.html)、
  [CloudFront のレスポンスヘッダーポリシー](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/adding-response-headers.html)
