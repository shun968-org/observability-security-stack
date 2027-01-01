# ADR-0003: API の入口は API Gateway の HTTP API にする

- ステータス: 置換済み（ADR-0009）
- 日付: 2026-12-30
- 関連: observability-security-stack の ADR-0006(メインの構成)、observability-security-stack-serverless の ADR-0002(国内限定の条件を外した構成)、[ADR-0001](0001-use-lambda-and-dsql.md)、[ADR-0002](0002-serve-frontend-from-s3-without-cloudfront.md)、[design.md](../design.md)(この構成)

## コンテキスト

CloudFront を外したので(ADR-0002)、observability-security-stack-serverless の入口の作り方はそのまま使えない。
あちらでは、Lambda の Function URL を `AuthType: AWS_IAM` にし、CloudFront の OAC に署名させて非公開にしていた。OAC は CloudFront の機能なので、CloudFront がなければ Function URL はパブリックに公開するか、認証をアプリ自身に持たせることになる。

フロントエンドは S3 の別オリジンになる(ADR-0002)ので、CORS はどの案でも要る。
Function URL は独自ドメインを持てず、WAF も付けられない。

| 観点 | API Gateway HTTP API(東京) | Function URL を直接公開 | ALB(メイン) |
| --- | --- | --- | --- |
| 国内限定 | 満たす。東京リージョンで終端 | 満たす。`*.lambda-url.ap-northeast-1.on.aws` | 満たす |
| 独自ドメイン(HTTPS) | 持てる(ACM 東京) | 持てない | 持てる |
| WAF | 付けられるか未確認(REST API なら付けられる) | 付けられない | 付けられる |
| 認証 | JWT オーサライザーを置ける | アプリ内に自前で持つ | アプリ内または Cognito の統合 |
| CORS | API Gateway で宣言できる | Function URL の CORS 設定で宣言できる | アプリで返す |
| 費用 | $1.29/100 万リクエスト(東京) | $0 | ALB 月 $17.74 とタスク |
| POST/PUT の制約 | ない | なし。ただし認証はアプリ自前 | なし |

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| Lambda の Function URL を直接公開する | 費用は $0 だが、独自ドメインを持てず、WAF も付けられず、認証もレート制限もアプリ自身に持たせることになる。入口の保護を 1 か所に置けない |
| API Gateway の REST API を使う | WAF を付けられることは確実だが、HTTP API より単価が高い。まず HTTP API で要件を満たせるかを確かめる |
| ALB を入口にする(メインと同じ) | ALB は VPC に置くリソースなので、VPC なしで守れるこの構成の利点(ADR-0001)が消える |

## 決定

**API の入口は API Gateway の HTTP API(東京リージョン)にする。Lambda はその統合の後ろに置く。認証は Cognito のユーザープールと JWT オーサライザーで、CORS は API Gateway で宣言する。独自ドメインを使う場合は ACM の証明書を東京リージョンに置く。**

判断の根拠:

1. **国内限定を守れる。** API Gateway のエンドポイントと ACM の証明書は東京リージョンに置ける。CloudFront のように us-east-1 に証明書を置く必要がない。
2. **入口の保護を 1 か所に置ける。** 認証(JWT オーサライザー)、CORS の許可オリジン、スロットリングを API Gateway に持たせる。Lambda のアプリは到着したリクエストの処理に専念する。
3. **POST と PUT の制約がない。** CloudFront の OAC を Function URL に使う場合の `x-amz-content-sha256` の制約(observability-security-stack-serverless の ADR-0002)は、最初から存在しない。
4. **費用は検証の規模では無視できる。** 東京で $1.29/100 万リクエスト。月 100 万リクエストなら $1.29 である。

受け入れた不利益:

- WAF が API Gateway の HTTP API に付けられるかは、この ADR の時点で未確認である。付けられなければ、REST API への置き換えか、WAF なしで受けるかを検証 R8 の結果で決める。
- Cognito のユーザープールが構成に増える。無料枠(月 5 万アクティブユーザー)の範囲なら費用は $0 だが、管理する部品は 1 つ増える。
- CloudFront の DDoS の吸収はない。Shield Standard と、API Gateway のスロットリングと GuardDuty(ADR-0004)で受ける。

## 結果

- Lambda は API Gateway の統合の後ろに隠れる。Function URL は無効にするか、`AuthType: AWS_IAM` にして直接の呼び出しを拒否する。
- 認証は Cognito のユーザープールが発行する JWT を API Gateway のオーサライザーで検証する。アプリはクレームを受け取るだけである。
- 独自ドメインを使うなら、ACM の証明書は東京リージョンに置く。CloudFront が要らないので us-east-1 には何も置かない。
- WAF の可否は検証 R8 で確かめる。付けられるなら WebACL をこの API Gateway に付ける。
- 費用はリクエストに比例する。検証の規模(月 100 万リクエスト)なら $1.29 である。
- 2027-01-01 追記:公式ドキュメントで、AWS WAF が保護できる地域リソースの一覧には API Gateway の REST API だけがあり、HTTP API は含まれないことを確認した("You can use AWS WAF to protect the following regional resource types: Amazon API Gateway REST API ...")。HTTP API には WAF を付けられないので、WAF なしで受ける(API Gateway のスロットリング、JWT オーサライザー、Shield Standard)。WAF を要件にするなら REST API に替える。その場合、東京の単価は $4.25/100 万リクエスト(HTTP API は $1.29)で、WAF の費用(2027-02-01 以降は保護するリソース 1 つあたり $0.01/時間、約 $7.30/月)が加わる。検証 R8 は「付けられない」で確定した。
- 2027-01-01 追記:Cognito の無料枠は、現在の Essentials では月 10,000 アクティブユーザーである(5 万は旧 Lite の既存プールの枠)。検証の規模では費用は $0 である。
- 2027-01-01 追記:フロントエンドも同じ API Gateway の HTTP API から配信するようになり(ADR-0006)、フロントエンドと API は同一オリジンになった。CORS は要らなくなった。
- 参考:[API Gateway の料金](https://aws.amazon.com/api-gateway/pricing/)、[API Gateway の HTTP API](https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api.html)、[HTTP API の JWT オーサライザー](https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-jwt-authorizer.html)、[Amazon Cognito の料金](https://aws.amazon.com/cognito/pricing/)、[AWS WAF の料金](https://aws.amazon.com/waf/pricing/)

- 2027-01-01 追記: API Gateway の REST API(東京、リージョナルエンドポイント)+ リージョナル AWS WAF に切り替えた([ADR-0009](0009-use-rest-api-and-regional-waf.md))。この決定(HTTP API を入口にする)は置き換えた。REST API の単価は東京で $4.25/100 万リクエスト、認証は `COGNITO_USER_POOLS` オーサライザーを使う。
