# ADR-0006: フロントエンドは CloudFront を使わず、ECS のサービスとして ALB の配下に置く

- ステータス: 採用
- 日付: 2026-12-29
- 関連: [ADR-0004](0004-keep-containers-private-and-use-vpc-endpoints.md)、[ADR-0005](0005-split-api-and-web-into-separate-ecs-services.md)、[architecture-decision.md](../architecture-decision.md)(フロントエンドの置き場所)

## コンテキスト

Web のフロントエンドを置く場所の候補は、S3 に置いて CloudFront で配るか、
ECS のサービスとして ALB の配下に置くかである。
一般的には、静的ファイルだけで配れるなら S3 + CloudFront のほうが軽く、安い。

このリポジトリでは、通信の経路と処理の場所を国内に限定する要件がある前提とする。
CloudFront はグローバルなサービスで、世界中のエッジロケーションでリクエストを受ける。
利用者に最も近い(遅延の小さい)エッジに振り分けられ、エッジを日本国内に固定する設定はない。

| CloudFront の点 | 何が起きるか |
| --- | --- |
| 地理的制限(geo restriction) | 許可した国・拒否した国の利用者を判定する機能である。処理やキャッシュの場所を日本に固定するものではない。日本の利用者にだけ返す設定にしても、リクエストを受けたエッジが国内である保証にはならない |
| TLS の終端、キャッシュ | エッジで行われる |
| CloudFront Functions | エッジで動く。Lambda@Edge の関数は us-east-1 に置き、エッジで動かす |
| ACM の証明書 | us-east-1 に置く必要がある |
| WAF | グローバル側のリソースになる |

また、このリポジトリはサービスをまたいだトレースの伝搬を確かめる。S3 と CloudFront には、サーバーのプロセスがない。
[ADR-0004](0004-keep-containers-private-and-use-vpc-endpoints.md) で、インターネットから届くのは ALB だけと決めた。CloudFront を足すと、公開する入口がもう 1 つ増える。

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| S3 + CloudFront で静的ファイルを配る | CloudFront のエッジを日本国内に固定できず、国内限定の要件に合わない。公開する入口が ALB と CloudFront の 2 つになる。サーバーのプロセスがなく、トレースの伝搬を確かめられない |
| CloudFront を ALB の前段に置く | 同じく国内限定の要件に合わない。API の通信もエッジを通る |
| ECS の Web サービスを ALB(東京)の配下に置く | — |

## 決定

**Web のフロントエンドは、ECS(Fargate)のサービスとして、東京リージョンの ALB の配下に置く。CloudFront と S3 の静的配信は使わない。静的ファイルは nginx などのコンテナで配り、サーバー側で描画する場合はアプリを動かす。API と同じ ALB の同じホスト名で、パス(`/` と `/api`)によって振り分ける。**

判断の根拠:

1. **国内限定の要件に合う。** リクエストは東京リージョンの ALB と ECS で完結する。ACM の証明書も東京リージョンに置ける。
2. **トレースの伝搬を確かめられる。** Web のプロセスから API へ `traceparent` を渡せる(ADR-0005)。
3. **公開する入口を ALB だけに保てる。** ADR-0004 の決定と揃う。
4. **CORS が要らない。** 同じホスト名で配るので、フロントエンドと API は同じオリジンになる。

## 結果

- 静的ファイルを配るだけでも、コンテナイメージの更新と脆弱性対応が要る。S3 + CloudFront なら要らない手間である。
- CloudFront のエッジキャッシュと DDoS の吸収は得られない。DDoS は ALB と Shield Standard で受け、WAF は ALB に付ける。
- タスクの費用がかかる。Web は 0.25 vCPU、0.5 GB で月 $11.25 から(Collector 込みの試算は ADR-0005)。ALB は既存のものを使う。
- CloudFront を使えない理由と、国内限定の要件がない場合の判断基準(S3 + CloudFront が候補になる)は、[architecture-decision.md の「フロントエンドの置き場所」](../architecture-decision.md#フロントエンドの置き場所)に書いた。
- 将来 CDN が必要になったら、国内限定の要件と両立するかを確かめて、別の ADR で決める。
- 2026-12-29 追記:ブラウザが同じ ALB の `/` と `/api` を呼ぶので、内部向けの ALB は要らない。SSR などでタスクから API を呼ぶ場合は、プライベートサブネットのタスクからインターネット向けの ALB へは届かないため、内部向けの ALB か ECS Service Connect で経路を作る。基準は [architecture-decision.md の「内部向けの ALB を使うか」](../architecture-decision.md#内部向けの-alb-を使うか)に書いた。
- 参考:[CloudFront とは(世界中のエッジロケーション)](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/Introduction.html)、[CloudFront の地理的制限](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/georestrictions.html)、[CloudFront で使う証明書(ACM は us-east-1)](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/cnames-and-ssl.html)
- 2026-12-30 追記:地理的制限が制御するのは「誰に返すか」だけで、処理するエッジの場所は固定できないことを図解した([cloudfront-geo-restriction.drawio](../images/cloudfront-geo-restriction.drawio)、[PNG](../images/cloudfront-geo-restriction.png))。architecture-decision.md の「なぜ CloudFront では国内に限定できないか」に載せた。
