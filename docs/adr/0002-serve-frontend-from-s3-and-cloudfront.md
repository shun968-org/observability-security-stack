# ADR-0002: 要件が緩い構成ではフロントエンドを S3 と CloudFront で配信する

- ステータス: 採用
- 日付: 2026-12-30
- 関連: observability-security-stack の ADR-0006(メインの構成)、[ADR-0001](0001-use-lambda-and-dsql.md)、[architecture-decision.md](../architecture-decision.md)(要件が緩い構成)

## コンテキスト

メインの構成には「通信の経路と処理の場所を国内に限定する」条件があり、CloudFront は使えない。
そのため、フロントエンドも ECS のサービスとして東京リージョンの ALB の配下に置いた(observability-security-stack の ADR-0006)。

要件が緩い構成では、この条件がない。
フロントエンドは静的ファイルなので、S3 に置いて CloudFront から配信すれば、計算資源もパッチ当ても要らない。
API は Lambda の Function URL にした(ADR-0001)ので、同じ CloudFront のディストリビューションで `/` と `/api/*` を振り分けられる。

| 観点 | S3 + CloudFront | ECS + ALB(メイン) |
| --- | --- | --- |
| 計算資源の管理 | ない | コンテナの更新と脆弱性対応が要る |
| 公開する面 | CloudFront だけ。S3 は OAC で非公開にする | ALB が公開される |
| 国内限定 | 満たさない。世界のエッジで配信し、経路と処理の場所を国内に固定できない | 東京リージョン内で完結する |
| 費用 | 転送料とリクエスト数に比例。固定費はほぼない | タスクの時間課金(最低月 $11.25) |

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| CloudFront を使わず、API の Function URL を直接公開する | フロントエンドと API が別のオリジンになり CORS が要る。WAF も入口ごとに付けることになる |
| API を API Gateway の HTTP API の後ろに置く | 構成が増える。OAC の POST の制約(下に書いた)を避けるときの候補として残す |
| フロントエンドも Lambda の Web アプリとして動かす | 静的ファイルに計算資源は要らない |

## 決定

**フロントエンドは S3 に置き、CloudFront から OAC で配信する。API は Lambda の Function URL を CloudFront のオリジンにし、OAC で署名する。**

- S3 は OAC で非公開にし、CloudFront のディストリビューションだけが読めるようにする。
- Lambda の Function URL は `AuthType` を `AWS_IAM` にし、CloudFront の OAC で署名する。Function URL を直接呼ぶと 403 になる。
- 1 つのディストリビューションで、`/` は S3、`/api/*` は Lambda の Function URL に振り分ける。フロントエンドと API は同じホスト名になり、CORS は要らない。
- WAF は CloudFront に付ける。
- 証明書は ACM を us-east-1 に置く(CloudFront 用)。

**POST と PUT の制約:** CloudFront の OAC を Lambda の Function URL に使うとき、POST と PUT では、クライアントが本文の SHA-256 を `x-amz-content-sha256` ヘッダに付ける必要がある(Lambda は署名のない本文を受け付けない)。
ブラウザから送るなら、フロントエンドで SHA-256 を計算して付ける。
付けたくない場合は、API のオリジンを API Gateway の HTTP API にする(東京で $1.29/100 万リクエスト)。

## 結果

- 計算資源の管理とパッチ当てが要らない。
- **国内限定は満たさない。** CloudFront は世界のエッジで配信し、経路と処理の場所を国内に固定できない(observability-security-stack の ADR-0006)。この構成は、その条件がない場合にだけ使う。
- CloudFront の費用は、定額プラン(Free は月 $0 で 100 万リクエスト、100 GB。Pro は月 $15 で 1,000 万リクエスト、50 TB)か、従量課金(日本向けはデータ転送 $0.114/GB、HTTPS リクエスト $0.012/1 万)である。
- OAC の POST の制約は、検証 R2 で確かめる。通らなければ API Gateway の HTTP API に替える。
- 参考:[CloudFront の料金](https://aws.amazon.com/cloudfront/pricing/)、[Lambda の Function URL のオリジンに OAC を付ける](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/private-content-restricting-access-to-lambda.html)、[API Gateway の料金](https://aws.amazon.com/api-gateway/pricing/)、[AWS WAF の料金](https://aws.amazon.com/waf/pricing/)
