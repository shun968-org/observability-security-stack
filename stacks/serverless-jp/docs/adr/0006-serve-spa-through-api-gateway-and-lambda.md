# ADR-0006: SPA は非公開の S3 に置き、API Gateway の HTTP API と Lambda 経由で配信する

- ステータス: 採用
- 日付: 2027-01-01
- 関連: [ADR-0002](0002-serve-frontend-from-s3-without-cloudfront.md)(置き換えの対象)、[ADR-0003](0003-use-api-gateway-as-api-entry.md)、[ADR-0007](0007-do-not-use-waf-on-http-api.md)、[ADR-0009](0009-use-rest-api-and-regional-waf.md)、[design.md](../design.md)(serverless-jp 構成)

## コンテキスト

ADR-0002 では、CloudFront を外して国内限定を守るために、S3 の東京リージョンの REST エンドポイントから静的 SPA を直接配信し、バケットを公開する決定をした。
この形には次の問題がある。

1. **費用が青天井になる。** バケットが公開されているので、ダウンロードを頻発されると S3 のデータ転送料(東京で $0.114/GB)と GET のリクエスト料が、回数と量に比例して増え続ける。上限を決める仕組みがない。
2. **入口の制御が効かない。** S3 の静的配信には WAF もレート制限も認証も帯域の上限も付けられない。取得の集中を止める手段がない。
3. **攻撃面が広い。** 公開するために Block Public Access を外す必要があり、バケットポリシーの誤りがそのまま全体公開になる。
4. **独自ドメインを持てず、CORS が要る。** フロントエンドは S3 のホスト名になり、API とは別のオリジンになる。

国内限定を守るため CloudFront は引き続き使わない(ecs 構成の ADR-0006)。CloudFront を使わずに、公開の入口を 1 つにまとめて制御を効かせる方法を比べる。

| 観点 | 非公開 S3 + API Gateway + Lambda(採用) | S3 公開の直接配信(ADR-0002) | S3 + CloudFront | ECS + ALB |
| --- | --- | --- | --- | --- |
| 国内限定 | 満たす(API Gateway は東京) | 満たす | 満たさない | 満たす |
| S3 の公開 | 不要(Block Public Access 全有効) | 要る | 不要(OAC) | 不要 |
| 費用の上限 | ルート単位スロットリングと予約同時実行で回数を抑えられる。データ転送は完全な上限なし | ない | CloudFront の従量 | 固定費(タスク、ALB) |
| WAF | HTTP API には付けられない(ADR-0007) | 付けられない | 付けられる | 付けられる |
| レート制限 | API Gateway でルートごとに設定できる | ない | ある | アプリで持つ |
| 認証 | API のルートに JWT オーサライザー | アプリ自前 | アプリ自前 | アプリまたは Cognito |
| 独自ドメイン(ACM 東京) | 使える(リージョナルカスタムドメイン) | 使えない | us-east-1 の証明書が要る | 使える |
| フロントエンドと API のオリジン | 同じ(CORS 不要) | 別(CORS が要る) | 同じ | 同じ |

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| S3(東京)の公開バケットから直接配信する(ADR-0002) | 費用が青天井で、WAF・レート制限・認証・帯域の上限が付けられない。Block Public Access を外す必要がある |
| S3 + CloudFront で配る | エッジを国内に固定できず、国内限定を満たさない |
| SPA を Lambda のデプロイパッケージに同梱する | S3 と GET は要らなくなるが、フロントエンドを更新するたびに Lambda をデプロイし直すことになる。静的ファイルは S3 に分ける。予備の案として残す |
| ECS + ALB の配下に置く(ecs 構成) | 国内限定は守れるが、タスクの常時費用とコンテナの管理が戻る |
| フロントエンドを Lambda の Function URL で配る | 独自ドメインが持てず、WAF も付けられず、API と入口が 2 つに分かれる |

## 決定

**S3 は非公開(Block Public Access を 4 つとも有効、バケットポリシーでも公開しない)にし、SPA の配信は API Gateway の HTTP API(東京)の静的配信ルートに通す。静的配信の Lambda が S3 から `GetObject` で取得して返す。API と同じ入口・同じオリジンにまとめる。**

- ルートは 2 つに分ける。
  - `GET /` と `GET /{proxy+}`(JWT オーサライザーなし): 静的配信の Lambda が S3 から取得し、Content-Type とキャッシュのヘッダーを付けて返す。見つからないパスには `index.html` を返す(またはハッシュルーティングにする)。
  - `ANY /api/{proxy+}`(Cognito の JWT オーサライザーあり): API の Lambda が処理する。
- S3 のバケットポリシーと実行ロールで、静的配信の Lambda にだけ `s3:GetObject` を許す。
- 独自ドメインは API Gateway のリージョナルカスタムドメイン(ACM 東京)をフロントエンドと API の両方に使う。
- 費用の上限を作る。値は仮の設定で、検証 R12 で調整する。
  - API Gateway のルート単位スロットリング: 静的配信 rate 5 rps・burst 10、API rate 5 rps・burst 10。
  - Lambda の予約同時実行: 静的配信 5、API 5。
  - CloudWatch アラーム(Lambda の Throttles、API Gateway の 4XX/5XX、DSQL の DPU、概算料金)と AWS Budgets(月 $50 でアラート。最初の 2 つは無料)。

判断の根拠:

1. **費用の上限を作れる。** 回数はスロットリングと予約同時実行で抑えられる。公開の入口が API Gateway の 1 つになり、CloudWatch で回数と費用を見られる。
2. **攻撃面を減らせる。** S3 は非公開のままで、Block Public Access を外さない。利用者から直接届くのは API Gateway だけになる。
3. **国内限定を守れる。** API Gateway のエンドポイントも Lambda の実行も S3 へのアクセスも東京リージョンで完結する。
4. **構成が単純になる。** フロントエンドと API が同一オリジンになり、CORS が要らない。独自ドメインも 1 つで済む。

受け入れた不利益:

- **データ転送量には完全な上限がない。** スロットリングは回数を抑えるが、バイト数はレスポンスサイズとの積で決まる。平均 100 KB で両ルートが上限に張り付くと約 $228/月、1 MB なら約 $1,625/月、同期の上限の 6 MB なら約 $9,750/月になる。配信するファイルを小さく保つ。
- **スロットリングは厳密な上限ではない。** 公式ドキュメントに "Throttles are applied on a best-effort basis and should be thought of as targets rather than guaranteed request ceilings." とある。
- **静的配信の分だけ費用が増える。** 静的ファイルの取得ごとに API Gateway のリクエスト料($1.29/100 万)と Lambda の実行が乗る。S3 の GET($0.0037/10,000)もかかる。検証の規模では無料枠に収まる。
- **WAF は付けられない。** HTTP API は WAF の対象外なので、WAF が要件なら REST API に替える(ADR-0007)。
- **Lambda の同期レスポンスは 6 MB まで。** それより大きい静的ファイルは置けない。
- **S3 から API Gateway へ戻る転送は課金されない。** 課金されるのは API Gateway からインターネットへの転送(EC2 のデータ転送料と同じ、東京で $0.114/GB)である。

## 結果

- ADR-0002 は置き換えた(ステータスは「置換済み（ADR-0006）」)。
- S3 は非公開のままになり、Block Public Access の 4 つを有効にできる。
- フロントエンドと API は同じ API Gateway のオリジンになり、CORS は要らなくなった。
- 独自ドメイン(ACM 東京)がフロントエンドと API の両方に使えるようになった。
- 静的配信の Lambda が増える。ADOT の Lambda レイヤーは API の Lambda にだけ付ける(静的配信は計測の対象外。CloudWatch の Lambda メトリクスと API Gateway のメトリクスで見る)。
- スロットリング時の最悪月額の概算は [abuse-and-cost.md](../abuse-and-cost.md) の「費用の上限」にある(両ルート 5 rps、データ転送 100 KB 前提で約 $228/月)。
- 参考:[Amazon API Gateway の料金](https://aws.amazon.com/api-gateway/pricing/)、[HTTP API のスロットリング](https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-throttling.html)、[Lambda の予約同時実行](https://docs.aws.amazon.com/lambda/latest/dg/configuration-concurrency.html)、[Lambda のクォータ(同期の 6 MB)](https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html)、[S3 の Block Public Access](https://docs.aws.amazon.com/AmazonS3/latest/userguide/access-control-block-public-access.html)、[AWS Budgets の料金](https://aws.amazon.com/aws-cost-management/aws-budgets/pricing/)

- 2027-01-01 追記: 悪用・大量アクセス対策を見直した([ADR-0008](0008-abuse-and-cost-guardrails.md))。静的配信の burst を 10 から 20 に上げ、ステージ既定のスロットリング(5 rps・burst 10)、Cognito のセルフサインアップ無効化、CloudWatch アラーム 9 本、AWS Budgets の月額 $50 と日額 $5 を加えた。最悪月額の概算は、DSQL の DPU の計算誤り(12.96M DPU は $128.60)を直すと約 $228/月ではなく約 $357/月(静的 100 KB・1 DPU/req 前提)になる。`429` の課金有無は未確認である。
- 2027-01-01 追記: 入口を API Gateway の REST API(東京、リージョナル)+ リージョナル AWS WAF に替えた([ADR-0009](0009-use-rest-api-and-regional-waf.md))。S3 を非公開にして API Gateway + Lambda で配信する決定と、静的配信を Lambda のプロキシ統合にする点は変わらない。REST API では静的配信のルートを `GET /`・`GET /{proxy+}`、API のルートを `ANY /api/{proxy+}`(`COGNITO_USER_POOLS` オーサライザー)にする。スロットリングは REST API のステージ既定とメソッド単位で設定する。最悪月額の概算は約 $456/月(WAF 込み、新料金)になる。
- 2027-01-02 追記: 見つからないパスの扱いは、ハッシュルーティングと 404 に決めた([ADR-0013](0013-route-spa-by-hash.md))。ログイン画面も SPA に置く([ADR-0012](0012-build-login-page-in-spa.md))。
