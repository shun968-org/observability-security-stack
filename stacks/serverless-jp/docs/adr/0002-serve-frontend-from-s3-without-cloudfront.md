# ADR-0002: フロントエンドは CloudFront を使わず、S3 の東京エンドポイントから直接配信する

- ステータス: 置換済み（ADR-0006）
- 日付: 2026-12-30
- 関連: observability-security-stack の ADR-0006(メインの構成)、observability-security-stack-serverless の ADR-0002(国内限定の条件を外した構成)、[ADR-0001](0001-use-lambda-and-dsql.md)、[ADR-0003](0003-use-api-gateway-as-api-entry.md)、[design.md](../design.md)(この構成)

## コンテキスト

メインの構成は「通信の経路と処理の場所を国内に限定する」条件から CloudFront を外し、フロントエンドを ECS のサービスとして東京リージョンの ALB の配下に置いた(observability-security-stack の ADR-0006)。
CloudFront を外した理由は、(1) エッジロケーションを日本国内に固定する設定がなく、地理的制限(geo restriction)も処理やキャッシュの場所の固定にはならない、(2) TLS の終端とキャッシュがエッジで行われる、(3) 証明書が us-east-1 に置かれる、の 3 つである。

このとき外されたのは CloudFront であって、静的配信そのものではない。
S3 の東京リージョンの REST エンドポイント(`https://<バケット>.s3.ap-northeast-1.amazonaws.com`)は、リクエストの受け付けも TLS の終端も東京リージョンで行う。
静的な SPA なら、計算資源もパッチ当ても要らず、国内限定を守ったまま S3 単体で配信できる。

| 観点 | S3 の東京エンドポイント直接 | CloudFront + S3(serverless 構成) | ECS + ALB(メイン) |
| --- | --- | --- | --- |
| 国内限定 | 満たす。東京リージョンで完結 | 満たさない(ADR-0006) | 満たす |
| 計算資源の管理 | ない | ない | コンテナの更新と脆弱性対応が要る |
| 公開する面 | バケットがパブリック読み取りになる | CloudFront だけ。S3 は OAC で非公開 | ALB が公開される |
| 独自ドメイン(HTTPS) | 持てない | 持てる | 持てる(ACM 東京) |
| WAF | S3 には付けられない | CloudFront に付ける | ALB に付ける |
| エッジキャッシュ・DDoS の吸収 | ない | ある | ない(Shield Standard) |
| 固定費 | ほぼ 0 | Free プランで $0 | タスクの時間課金(最低月 $11.25) |

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| S3 + CloudFront で配る(observability-security-stack-serverless と同じ) | CloudFront のエッジを日本国内に固定できず、国内限定の要件に合わない(observability-security-stack の ADR-0006) |
| ECS の Web サービスを ALB の配下に置く(メインと同じ) | 国内限定は守れるが、常時起動のタスクの費用とコンテナの管理が戻る。静的ファイルに計算資源は要らない |
| フロントエンドを Lambda で動かす(Lambda Web Adapter など) | SSR なら候補になるが、静的 SPA に計算資源は要らない。呼び出しごとの課金も増える |
| API Gateway で静的ファイルも配る | 同じオリジンにできるが、静的ファイルの取得ごとに API Gateway のリクエスト課金が乗る。静的配信には向かない |

## 決定

**フロントエンドの静的ファイルは S3 の東京リージョンに置き、バケットの REST エンドポイント(HTTPS)から直接配信する。CloudFront も OAC も使わない。API とは別のオリジンになり、CORS は API 側で受け入れる(ADR-0003)。**

- バケットポリシーで、静的ファイルの GET だけをパブリックに許可する。
- S3 静的ウェブサイトホスティングのエンドポイントは HTTPS に対応しないので、REST エンドポイントの方を使う。
- 証明書は S3 のエンドポイントが既定で持つものを使う。ACM の証明書は API 側にだけ置く(ADR-0003)。

判断の根拠:

1. **国内限定を守れる。** リクエストの経路、TLS の終端、ファイルの取得がすべて東京リージョンで完結する。
2. **計算資源が要らない。** コンテナの更新も脆弱性対応もない。メインの構成がこのために払っているタスクの費用と手間が消える。
3. **費用はほぼ 0 のまま。** GET リクエストは 1000 件あたり $0.0004 程度、転送は $0.114/GB で、検証の規模なら月数ドルに満たない。

## 結果

- **独自ドメインの HTTPS は持てない。** ホスト名は `<バケット>.s3.ap-northeast-1.amazonaws.com` になる。S3 の REST エンドポイントは ACM の証明書を付けられない。ブランド名のドメインで配る要件があるなら、この構成は向かない。
- **CORS が要る。** フロントエンドと API(ADR-0003)は別のオリジンになる。ブラウザからの API 呼び出しに CORS を付け、API 側で許可のオリジンを制限する。
- **REST エンドポイントにインデックスドキュメントの設定がない。** ディレクトリのパス(`/orders/` など)で `index.html` を返す既定の動作がないので、SPA のパスルーティングは、ビルド時に各パスへファイルを置くか、ハッシュルーティングで済ませる。
- **WAF を S3 には付けられない。** 静的ファイルの改ざんはないが、取得の集中には S3 自身のスケールで受けるしかない。
- **エッジキャッシュと DDoS の吸収がない。** 国内の利用者なら S3 東京への遅延は小さいが、配信が東京リージョンの 1 点になる。
- 2027-01-01 追記:公式ドキュメントで、S3 の REST エンドポイントは `https://<bucket-name>.s3.<region-code>.amazonaws.com/<key-name>` 形式でリージョンごとにあり、旧グローバルエンドポイント(`s3.amazonaws.com`)は既定で US East (N. Virginia) にルーティングされる("Requests made with the legacy global endpoint go to the US East (N. Virginia) Region by default.")ことを確認した。必ず `s3.ap-northeast-1.amazonaws.com` を使う。静的ウェブサイトエンドポイントは HTTPS に対応しないため使わない。
- 2027-01-01 追記:公開バケットの直接配信は、ダウンロードを頻発されるとデータ転送料が青天井になり、WAF・レート制限・認証・帯域の上限が付けられず、Block Public Access を外す必要がある。この決定は [ADR-0006](0006-serve-spa-through-api-gateway-and-lambda.md) で置き換えた(ステータスを「置換済み（ADR-0006）」にした)。
- 参考:[S3 の料金](https://aws.amazon.com/s3/pricing/)、[S3 の REST エンドポイントと静的ウェブサイトホスティングの違い](https://docs.aws.amazon.com/AmazonS3/latest/userguide/WebsiteEndpoints.html)、[S3 の CORS の設定](https://docs.aws.amazon.com/AmazonS3/latest/userguide/EnableCorsOperations.html)
