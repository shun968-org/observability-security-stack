# ADR-0009: API Gateway の REST API とリージョナル AWS WAF を入口にする

- ステータス: 採用
- 日付: 2027-01-01
- 関連: [ADR-0003](0003-use-api-gateway-as-api-entry.md)(置き換えの対象)、[ADR-0006](0006-serve-spa-through-api-gateway-and-lambda.md)、[ADR-0007](0007-do-not-use-waf-on-http-api.md)(置き換えの対象)、[ADR-0008](0008-abuse-and-cost-guardrails.md)、[ADR-0010](0010-dynamic-ip-deny-list.md)、[ADR-0011](0011-reject-function-url-only-entry.md)、[design.md](../design.md)(serverless-jp 構成)

## コンテキスト

当初は、国内限定を守りながら費用を抑えるために、入口を API Gateway の HTTP API(東京)に集約し、WAF は付けない決定をした(ADR-0003、ADR-0006、ADR-0007)。
HTTP API は東京で $1.29/100 万リクエストと安く、独自ドメインと ACM 東京、JWT オーサライザー、ルート単位スロットリングを使えた。

しかし、次の 2 点で費用の上限と悪用対策を固められないことが分かった。

1. **HTTP API には WAF を付けられない。** 公式ドキュメントの「Resources that you can protect with AWS WAF」の地域リソースの一覧に Amazon API Gateway の REST API はあるが、HTTP API はない(2027-01-01 確認)。L7 のシグネチャ検査、ボット対策、IP reputation、IP 単位のレート制限・拒否リストを使えない。
2. **`429` の課金有無が公式ドキュメントに明記されていない。** API Gateway の料金ページは「受け取った API 呼び出しに対して課金する」とあるが、スロットリングで返した `429` が課金対象かは書かれていない。課金されるとしたら、スロットリングでは API Gateway のリクエスト料に上限を作れない。

あわせて、ユーザーから次の決定があった。serverless-jp 構成は「案 C」= API Gateway の REST API(東京、リージョナル)+ リージョナル AWS WAF に切り替える。理由は、WAF の IP 拒否リストやボット対策を要件にでき、国内限定(CloudFront を使わない)を維持したまま入口の防御層を厚くできるためである。

| 観点 | 案 C: REST API + リージョナル WAF(採用) | 案 B: HTTP API(WAF なし) | 案 A: Lambda Function URL に一本化 |
| --- | --- | --- | --- |
| 国内限定 | 満たす(東京のリージョナルエンドポイント) | 満たす | 満たす(`*.lambda-url.ap-northeast-1.on.aws`) |
| 独自ドメインと ACM 東京 | 使える(リージョナルカスタムドメイン) | 使える | 使えない |
| WAF | 付けられる(レートベース、マネージドルール、Bot Control、IP セット) | 付けられない | 付けられない |
| 認証 | `COGNITO_USER_POOLS` オーサライザー(Lambda の前で `401`/`403`) | JWT オーサライザー | アプリで JWT を検証する |
| 費用(東京) | $4.25/100 万リクエスト + WAF(2027-02-01 以降 約 $7.30/月 + $0.60/100 万リクエスト) | $1.29/100 万リクエスト | Lambda の実行料だけ。予約同時実行で上限を固く作れる |
| 悪用時の上限 | WAF とスロットリングで抑える。`429` の課金有無に依存しない | `429` の課金有無が未確認で上限を固められない | 費用は上限内でも、同時実行の枯渇で可用性を守れない |

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| Lambda の Function URL に一本化する(案 A) | 入口の防御(WAF)が消え、認証・bot 対策・IP 拒否リストをアプリで自作することになる。未認証のリクエストも Lambda を起動し、予約同時実行の枯渇で正規利用者が全員 `429` になる。独自ドメインと ACM も使えない。詳細と脆弱性の一覧は [ADR-0011](0011-reject-function-url-only-entry.md) と [abuse-and-cost.md](../abuse-and-cost.md) の「案 A を採らない理由」にある |
| HTTP API のまま WAF を付けない(案 B) | WAF が付けられず、`429` の課金有無も不明で費用の上限を固められない。IP 単位の拒否リストとボット対策を要件にできない(ADR-0007 を置き換える) |
| CloudFront + WAF | エッジを国内に固定できず、国内限定を満たさない |
| ALB(ecs 構成) | ALB は VPC に置くリソースなので、VPC なしという前提が消える |

## 決定

**入口は API Gateway の REST API(東京、リージョナルエンドポイント)にし、そのステージにリージョナル AWS WAF の Web ACL(スコープ `REGIONAL`)を関連付ける。認証は Cognito のユーザープールオーサライザー(`COGNITO_USER_POOLS`)を API のルートに付け、静的配信と API は同じ REST API の 2 つのルートに分ける。**

- エンドポイントは `endpointConfiguration.types = REGIONAL` を明示する(REST API の既定はエッジ最適化で、CloudFront を経由するため)。
- ルートは 2 つに分ける。
  - `GET /` と `GET /{proxy+}`(オーサライザーなし): 静的配信の Lambda を Lambda プロキシ統合でつなぐ。Lambda が非公開の S3 から `GetObject` で取得して返す。SPA のフォールバック(`index.html`)、Content-Type、gzip、キャッシュのヘッダーを Lambda で制御できるので、S3 の AWS サービス統合ではなく Lambda プロキシ統合にする。
  - `ANY /api/{proxy+}`(`COGNITO_USER_POOLS` オーサライザー): API の Lambda(Go)を Lambda プロキシ統合でつなぐ。REST API は具体的なリソースを優先するので、`/api/*` は `/api/{proxy+}` に届く。
- 独自ドメインは API Gateway のリージョナルカスタムドメイン(ACM 東京)を SPA と API の両方に使う。
- WAF の Web ACL(東京)に次のルールを優先度順に置く。
  1. 優先度 0: Allow IP セット(`AllowIpSet`)の一致で Allow(後続のルールを評価しない)
  2. 優先度 1: Deny IP セット(`DenyIpSet`、動的 IP 拒否リスト)の一致で Block([ADR-0010](0010-dynamic-ip-deny-list.md))
  3. 優先度 2: レートベースルール(送信元 IP、評価ウィンドウ 300 秒、200 リクエストで Block)
  4. 優先度 3: `AWSManagedRulesCommonRuleSet`(Block)
  5. 優先度 4: `AWSManagedRulesAmazonIpReputationList`(Block)
  6. 優先度 5: `AWSManagedRulesAnonymousIpList`(Block)
  7. 優先度 6: `AWSManagedRulesBotControlRuleSet`(common レベル、Block。検証済みのボットは通す)
- WAF のログは CloudWatch Logs の `aws-waf-logs-` で始まるロググループ(東京)に送る。ログフィルタで Block になったリクエストだけを残し(それ以外は破棄)、`Authorization` ヘッダーと Cookie は伏せる。保持は 7 日。
- ルート単位のスロットリング(REST API のステージ既定 rate 5 rps・burst 10、静的配信 rate 5 rps・burst 20、API rate 5 rps・burst 10)、Lambda の予約同時実行(各 5)、CloudWatch アラーム 10 本(WAF の `BlockedRequests` を追加)、AWS Budgets(月 $50・日 $5)は維持する。

判断の根拠:

1. **入口で回数を抑えられる。** WAF のレートベースルール(1 IP あたり 5 分で 200 回)と動的 IP 拒否リストで、1 つの IP からの集中アクセスを API Gateway・Lambda・DSQL に届く前に止められる。`429` の課金有無にも依存しない。
2. **防御層を厚くできる。** マネージドルール(OWASP 系、IP reputation、Anonymous IP)と Bot Control common で、L7 の攻撃パターンとボットを入口で止められる。IP セットで Allow/Deny を明示的に管理できる。
3. **国内限定を守れる。** REST API のリージョナルエンドポイント、ACM 東京、リージョナル WAF、CloudWatch Logs はすべて東京リージョンに置ける。CloudFront は通らない。
4. **費用は検証の規模で把握できる。** REST API は東京で $4.25/100 万リクエスト、WAF は 2027-02-01 以降 1 リソースあたり約 $7.30/月 + $0.60/100 万リクエストである。正常時の合計は約 $33/月(HTTP API のときの約 $22 から +$11)。

受け入れた不利益:

- **費用が増える。** REST API の単価は HTTP API の約 3.3 倍で、WAF の固定費とリクエスト料が加わる。正常時で約 +$11/月、分散 IP の最悪時で約 $456/月(HTTP API のときは約 $357/月)になる。2027-01-31 までに構築する場合は WAF の旧料金でさらに増える(正常時 約 $47/月)。
- **WAF の誤検知で正当な利用者を止める可能性がある。** `AWSManagedRulesCommonRuleSet` の `SizeRestrictions_BODY`(8 KB 超のボディ)や `AWSManagedRulesAnonymousIpList` の `HostingProviderIPList`(VPN・ホスティング事業者の IP)は、正当な利用者に当たり得る。最初は Count で様子を見て、必要ならルールを Count に上書きする。
- **WAF のレートベースは厳密な上限ではない。** "AWS WAF applies rate limiting near the limit that you set, but does not guarantee an exact limit match." とあり、検知までに数分かかることがある。NAT や CGNAT で複数人が同じ IP を共有すると、1 IP あたり 200 回/5 分はその共有分に当たる。
- **WAF のリクエスト料はブロックしたリクエストにもかかる。** 1 IP からの集中アクセスでは、WAF を通過する件数は減っても、送り続けられる限り WAF のリクエスト料($0.60/100 万)はかかる。
- **`429` の課金有無は引き続き未確認である。** WAF で入口の上限を作るので `429` に依存しにくくなったが、検証 R12 で請求を確かめる。
- **ルートと統合の設定を作り直す。** REST API は HTTP API とリソース・メソッド・統合の書き方が違う(メソッド単位のオーサライザーとスロットリング、Lambda プロキシ統合)。構築済みの環境があれば移行作業が要る。

## 結果

- ADR-0003 と ADR-0007 は置き換えた(ステータスは「置換済み（ADR-0009）」)。
- 入口は API Gateway の REST API(東京、リージョナル)+ リージョナル AWS WAF になり、SPA と API は同じオリジンのままである(CORS は要らない)。
- 認証は Cognito の `COGNITO_USER_POOLS` オーサライザーで行う。REST API にも JWT オーサライザーがある(2027-01-01 確認)が、プールの全アプリクライアントのトークンを受け付ける `COGNITO_USER_POOLS` を選ぶ。
- WAF のルールと設定値は [abuse-and-cost.md](../abuse-and-cost.md) の「費用の上限」にある。動的 IP 拒否リストは [ADR-0010](0010-dynamic-ip-deny-list.md) にある。
- 4 ケースの月額概算(新料金): 正常時 約 $33、単一 IP 約 $36、分散 IP 約 $456、未使用時 約 $25。
- 検証は R8(REST API への WAF の関連付け)、R12(悪用時の上限)、R16(WAF のレートベースとマネージドルール)、R17(動的 IP 拒否リスト)、R18(WAF ログの最小化)で確かめる。
- 2027-01-02 追記: 入口を独自ドメインの 1 つに絞るため、既定の `execute-api` のエンドポイントは無効にする。公式ドキュメントに "they will receive a `403 Forbidden` status code."([Disable the default endpoint for REST APIs](https://docs.aws.amazon.com/apigateway/latest/developerguide/rest-api-disable-default-endpoint.html))とある。
- 2027-01-02 追記: ユーザ管理の API はパスに email が入る。WAF のログでは、`Authorization` と Cookie に加えて URI のパスとクエリも伏せ、リクエストのサンプリングを止める。API Gateway の実行ログとアクセスログは出さない。
- 参考:[Use AWS WAF to protect your REST APIs in API Gateway](https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-control-access-aws-waf.html)、[Resources that you can protect with AWS WAF](https://docs.aws.amazon.com/waf/latest/developerguide/how-aws-waf-works-resources.html)、[AWS WAF の料金](https://aws.amazon.com/waf/pricing/)、[API Gateway の料金](https://aws.amazon.com/api-gateway/pricing/)、[Control access to REST APIs using Amazon Cognito user pools as an authorizer](https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-integrate-with-cognito.html)、[Rate-based rule high-level settings in AWS WAF](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based-high-level-settings.html)、[AWS Managed Rules rule groups list](https://docs.aws.amazon.com/waf/latest/developerguide/aws-managed-rule-groups-list.html)、[AWS WAF Bot Control rule group](https://docs.aws.amazon.com/waf/latest/developerguide/aws-managed-rule-groups-bot.html)、[Sending web ACL traffic logs to a CloudWatch Logs log group](https://docs.aws.amazon.com/waf/latest/developerguide/logging-cw-logs.html)
- 2027-01-02 追記: WAF がブロックしたときの本文に、ゲートウェイレスポンス(`WAF_FILTERED`)でコード `WAF_BLOCKED` を付ける("The gateway response when a request is blocked by AWS WAF." [公式ドキュメント](https://docs.aws.amazon.com/apigateway/latest/developerguide/supported-gateway-response-types.html))。API は未登録の 403 に `USER_NOT_REGISTERED` を付け、画面はこのコードで文言を分ける。
- 2027-01-02 追記: 単一 IP の概算は、ブロックした分の WAF のログを入れて約 $56(1 日分)に直した。1 か月続くと約 $930 になり、上限はない。計算は [abuse-and-cost.md](../abuse-and-cost.md) にある。
