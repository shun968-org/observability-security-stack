# ADR-0007: WAF は付けず、API Gateway のスロットリングと予算で受ける(要件なら REST API に替える)

- ステータス: 置換済み（ADR-0009）
- 日付: 2027-01-01
- 関連: [ADR-0003](0003-use-api-gateway-as-api-entry.md)、[ADR-0006](0006-serve-spa-through-api-gateway-and-lambda.md)、[design.md](../design.md)(serverless-jp 構成)

## コンテキスト

フロントエンドと API の入口を API Gateway の HTTP API(東京)にまとめた(ADR-0003、ADR-0006)。
公開の入口になったので、WAF(レートベースルールやマネージドルール)を付けられるかどうかを確かめた。

公式ドキュメントの「Resources that you can protect with AWS WAF」の地域リソースの一覧には、Amazon API Gateway の REST API はあるが、HTTP API はない。
HTTP API には WAF を付けられない。WAF を付けるには REST API に替える必要があり、単価が上がる。

| 案 | WAF | 国内限定 | 費用(東京) |
| --- | --- | --- | --- |
| HTTP API + ルート単位スロットリング + 予約同時実行(採用) | なし | 満たす | $1.29/100 万リクエスト。通常の規模(月 100 万)で約 $1.29 |
| REST API + リージョナル WAF | あり(レートベースルール、マネージドルール) | 満たす | $4.25/100 万リクエスト + WAF。通常の規模で約 $12.15(差は約 +$10.86/月) |
| CloudFront + WAF | あり | 満たさない | CloudFront の従量 |
| Lambda の Function URL | 付けられない | 満たす | $0 |

WAF の費用は 2027-02-01 以降の新料金で、保護するリソース 1 つあたり $0.01/時間(約 $7.30/月)と、ベースのリクエスト $0.60/100 万リクエストである。プレミアムな保護(Bot Control など)は別に $5/100 万リクエストかかる。
スロットリング時の最悪(両ルート 5 rps、月 25.92M リクエスト)では、REST API は約 $133.01/月(HTTP API の $33.43 に対して約 +$99.58/月)になる。

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| API Gateway の REST API に替えて WAF を付ける | 費用が増える(通常時 +$10.86/月、スロットリング時 +$99.58/月)。レート制限は API Gateway のスロットリングで既に掛けられ、認証は JWT オーサライザーで API に掛けている |
| CloudFront に WAF を付ける | エッジを国内に固定できず、国内限定を満たさない |
| Lambda の Function URL に替える | WAF は付けられず、独自ドメインも持てない |
| WAF なしで受ける(採用) | L7 のシグネチャ検査やボット対策はない。スロットリングで回数は抑えられる |

## 決定

**serverless-jp 構成では WAF を使わない。API Gateway のルート単位スロットリング、Lambda の予約同時実行、Cognito の JWT オーサライザー、Shield Standard、GuardDuty で受ける。WAF が要件になった場合は、API Gateway の REST API(東京)に替えて、リージョナル WAF のレートベースルールとマネージドルールを付ける。**

判断の根拠:

1. **費用を優先する。** serverless-jp 構成の目的は、国内限定を守りながら費用を抑えることである。WAF は通常時でも +$10.86/月、スロットリング時は +$99.58/月 かかる。
2. **回数の制限は既にある。** レートベースルールの主な役割である回数の制限は、API Gateway のルート単位スロットリングと Lambda の予約同時実行で担える。
3. **入口は 1 つに集約されている。** 認証は API のルートにだけ付け、静的配信は未認証で通すが、回数はスロットリングで抑える。

受け入れた不利益:

- L7 の攻撃(既知の脆弱性を突くパターン、ボット、スクレイピング)をシグネチャで止める手段がない。スロットリングと Shield Standard の範囲で受ける。
- WAF が必須の要件になったら、REST API への置き換えが要る。ルート、統合(Lambda プロキシ)、独自ドメインの設定を作り直す。
- 2027-02-01 以降の WAF の新料金のうち、マネージドルールの課金(ベースの $0.60/100 万に含まれる範囲)は構築前に料金ページで確かめる。

## 結果

- WAF の費用は $0 で、API Gateway の HTTP API の単価($1.29/100 万リクエスト)のまま使える。
- 悪用への備えは、スロットリング、予約同時実行、CloudWatch アラーム、AWS Budgets に置く(ADR-0006、[abuse-and-cost.md](../abuse-and-cost.md) の「費用の上限」)。
- WAF が必要になったときの切り替え先と費用の目安をこの ADR に残した。
- 参考:[Resources that you can protect with AWS WAF](https://docs.aws.amazon.com/waf/latest/developerguide/how-aws-waf-works-resources.html)、[AWS WAF の料金](https://aws.amazon.com/waf/pricing/)、[Using rate-based rule statements in AWS WAF](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based.html)、[API Gateway の料金](https://aws.amazon.com/api-gateway/pricing/)、[API Gateway の HTTP API のスロットリング](https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-throttling.html)

- 2027-01-01 追記: 悪用・大量アクセス対策を点検し、WAF を付けない決定は維持した([ADR-0008](0008-abuse-and-cost-guardrails.md))。Cognito のユーザープールにはリージョナル WAF を関連付けられるが、セルフサインアップを無効にして MAU 課金の悪用を防ぐ。REST API + リージョナル WAF の費用は通常時 $12.15(差 +$10.86/月)、最悪時 $133.01(差 +$99.58/月)で、最悪時の合計は約 $456/月になる。WAF のレートベースルールは評価ウィンドウ 60〜600 秒(既定 300 秒)、レートの最小値は 10 リクエストで、厳密な上限ではない。
- 2027-01-01 追記: 方針を変え、API Gateway の REST API(東京、リージョナル)+ リージョナル AWS WAF を採用した([ADR-0009](0009-use-rest-api-and-regional-waf.md))。この決定(WAF を使わない)は置き換えた。WAF のレートベース、マネージドルール、Bot Control common、IP セット、動的 IP 拒否リストを付け、`429` の課金有無に依存せずに入口で回数を抑える。
