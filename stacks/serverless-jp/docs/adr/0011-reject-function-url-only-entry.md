# ADR-0011: 案 A(Lambda Function URL に一本化する入口)を採らない

- ステータス: 却下
- 日付: 2027-01-01
- 関連: [ADR-0003](0003-use-api-gateway-as-api-entry.md)、[ADR-0009](0009-use-rest-api-and-regional-waf.md)、[ADR-0010](0010-dynamic-ip-deny-list.md)、[design.md](../design.md)(serverless-jp 構成)

## コンテキスト

入口の候補として、API Gateway を使わずに Lambda の Function URL だけに一本化する案(案 A)を検討した。静的配信も API も Function URL で受け、認証はアプリ(Lambda)の中で行う。
費用は API Gateway のリクエスト料($1.29〜$4.25/100 万リクエスト)が消え、Lambda の予約同時実行で費用の上限も固く作れる。
しかし、serverless-jp 構成で守りたい「国内限定を VPC なしで守りつつ、悪用されても費用と可用性を守る」に対して、入口の防御層と可用性を失うことが分かった。

### 案 A で考えられる脆弱性と問題

| 区分 | 具体的な内容 |
| --- | --- |
| 入口の防御が消える(WAF なし) | L7 攻撃パターンを遮断するマネージドルール(OWASP 系)がない。SQLi、XSS、パストラバーサル、悪性入力をアプリだけで防ぐことになる |
| ボット・悪性 IP の遮断なし | IP reputation リスト、Anonymous IP リスト、Bot Control、Challenge/CAPTCHA が使えない |
| IP 単位のレート制限・拒否リストなし | `AuthType: NONE` の Function URL には WAF も IP 制限もない。拒否するリクエストでも Lambda が起動し、同時実行を消費する |
| 本文検査・サイズ制限なし | 同期の上限 6 MB まで Lambda に届く。巨大なペイロードで実行時間と同時実行を消費する |
| 独自ドメイン・ACM 証明書なし | ホスト名は `*.lambda-url.ap-northeast-1.on.aws` に固定で、ドメインの評判を持てない。HSTS などのヘッダは Lambda 側で返す必要がある |
| 未認証リクエストでも Lambda が起動する | API Gateway のオーサライザーのような Lambda 前の `401` がない。未認証のリクエストの分だけログの費用が増え、ログへの機密混入の機会も増える |
| JWT 検証の実装責任がアプリに移る | RS256 署名の検証、JWKS の取得とキャッシュ、`iss`・`aud`・`exp` の確認、アルゴリズム混乱の防止を自作する。検証漏れがそのまま全 API の露出につながる |
| 認可の掛け分け漏れ | パスごとに認可を掛ける実装で漏れると認証バイパスになる。トークンの即時失効もしにくい |
| 可用性(予約同時実行の枯渇) | 予約同時実行 5 を遅いリクエスト 5 本で埋めるだけで、正規の利用者が全員 `429` になる。費用はほぼ $0 で攻撃側のコストが低く、費用は上限内でも可用性は守れない |
| 関数の共有による枯渇 | 静的配信と API で同時実行を共有すると、静的ファイルの連打で API を枯渇させられる |
| キャッシュとルート制御がない | 静的ファイルも毎回 Lambda を起動し、連打が同時実行と実行時間を消費する。ルート単位のスロットリングがなく、同時実行が唯一の制御になる。CloudFront や Shield Advanced のような L7 DDoS の吸収もない |
| 監視・監査・運用 | API Gateway のメトリクス(`Count`、`4XXError`、`5XXError`、レイテンシ)とアクセスログがない。WAF の `BlockedRequests` と WAF ログがなく、IP 単位の分析や IP セットへの自動登録の材料が取れない。アプリでアクセスログを出すと CloudWatch Logs の費用が増え、出さなければ監査が残らない |

案 A を選ぶ場合の緩和策も検討した。

- 静的配信と API の関数を分け、予約同時実行も分ける
- JWT 検証を 1 か所に集約する
- ペイロードとタイムアウトを制限する
- アプリ内に簡易なレート制限を置く
- 同時実行 0 のサーキットブレーカーを用意する

しかし、これらを入れても、WAF のマネージドルールや Bot Control、IP 単位のレート制限、オーサライザーによる Lambda 前の拒否という入口の防御層は戻らない。アプリで攻撃を防ぐのは現実的でなく、防御層が薄く、bot 対策や IP 拒否リストを自作せねばならず、全体として削減コストに見合わない。

### 検討した選択肢

| 案 | 判定 | 理由 |
| --- | --- | --- |
| 案 C: API Gateway の REST API + リージョナル AWS WAF | 採用 | 入口で WAF のルール、IP 拒否、Bot Control、オーサライザーを掛けられる。国内限定を守れる([ADR-0009](0009-use-rest-api-and-regional-waf.md)) |
| 案 A: Lambda の Function URL に一本化 | 却下 | 入口の防御が消え、認証・bot 対策・IP 拒否を自作することになる。同時実行の枯渇で可用性を守れない。独自ドメインも使えない |
| 案 B: API Gateway の HTTP API(WAF なし) | 却下 | WAF が付けられず、`429` の課金有無も不明で費用の上限を固められない([ADR-0007](0007-do-not-use-waf-on-http-api.md) を置き換えた) |

## 決定

**案 A(Lambda の Function URL に一本化し、静的配信も API も Function URL で受ける構成)は採らない。入口は API Gateway の REST API(東京、リージョナル)+ リージョナル AWS WAF にする([ADR-0009](0009-use-rest-api-and-regional-waf.md))。**

判断の根拠:

1. **アプリで攻撃を防ぐのは現実的でない。** WAF のマネージドルール(OWASP 系)、Bot Control、IP reputation、IP 単位のレート制限・拒否リストが使えず、防御層が薄くなる。
2. **自作する範囲が大きい。** bot 対策、IP 拒否リスト、認証前の拒否(Cognito オーサライザーに相当するもの)を自作する必要があり、JWT の検証もアプリの責任になる。実装ミスがそのまま全 API の露出につながる。
3. **可用性を守れない。** 未認証のリクエストも Lambda を起動し、予約同時実行を攻撃者に占有される DoS になる。費用は上限内でも、正規の利用者は `429` で止まる。独自ドメインと ACM も使えない。
4. **削減コストに見合わない。** 費用は Lambda の予約同時実行で固く上限を作れるが、入口の防御と可用性を失う分、削減できるコスト(API Gateway の $1.29〜$4.25/100 万リクエスト)に見合わない。

## 結果

- 入口は API Gateway の REST API + リージョナル AWS WAF のままにする(ADR-0009)。
- 案 A を再検討する場合は、この ADR の脆弱性の一覧と緩和策を前提にする。緩和策を入れても入口の防御層は戻らないことを踏まえて判断する。
- 検証 R8〜R18 は案 C の構成を対象にする。
- 参考:[Lambda function URLs](https://docs.aws.amazon.com/lambda/latest/dg/lambda-urls.html)、[Resources that you can protect with AWS WAF](https://docs.aws.amazon.com/waf/latest/developerguide/how-aws-waf-works-resources.html)、[Control access to REST APIs using Amazon Cognito user pools as an authorizer](https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-integrate-with-cognito.html)、[API Gateway の料金](https://aws.amazon.com/api-gateway/pricing/)、[AWS WAF の料金](https://aws.amazon.com/waf/pricing/)
