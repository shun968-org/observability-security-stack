# ADR-0001: 要件が緩い構成では Lambda と Aurora DSQL を使う

- ステータス: 採用
- 日付: 2026-12-30
- 関連: observability-security-stack の ADR-0004、ADR-0007、ADR-0008(メインの構成)、[ADR-0002](0002-serve-frontend-from-s3-and-cloudfront.md)、[ADR-0003](0003-send-lambda-telemetry-with-adot-layer.md)、[design.md](../design.md)(要件が緩い構成)

## コンテキスト

メインの構成は、「通信の経路と処理の場所を国内に限定する」「実行環境を VPC のプライベートサブネットに置き、外への通信を VPC エンドポイントだけにする」「テレメトリをリージョンの外に出さない」という条件の下で決めた(observability-security-stack の ADR-0004、ADR-0006、ADR-0007、ADR-0008)。
そのため、ECS Fargate をプライベートサブネットに置き、NAT Gateway を持たず、9 種の VPC エンドポイント(月 $184.0)を置き、常時起動のタスク(最低月 $11.25)を動かす。
DB は VPC 内の RDS for PostgreSQL で、パスワードを Secrets Manager で管理し、DB の中身を調べるには SSM のポート転送の踏み台を置く。

要件が緩い場合、たとえば次の条件なら、この作りは過剰になる。

- 通信の経路と処理の場所を国内に限定しない
- 実行環境を VPC の外に置いてよい
- 使わない時間が長く、費用を 0 に近づけたい
- 個人の検証で、本番の DB の中身を守る要件はない

| 観点 | ECS Fargate + RDS(メイン) | Lambda + Aurora DSQL |
| --- | --- | --- |
| 常時かかる費用 | タスク、ALB、VPC エンドポイントで毎月かかる | ほぼ 0。使った分だけ |
| VPC | 要る(プライベートサブネット、セキュリティグループ) | 要らない。Lambda は VPC の外、DSQL はパブリックエンドポイント |
| DB の認証 | Secrets Manager のパスワード。ローテーションの Lambda が要る | IAM のトークンのみ。Secrets Manager が要らない |
| DB の接続 | タスクが接続を使い回す | 実行環境ごとにプールをモジュールスコープに置く。接続は最長 1 時間 |
| サイドカー | Collector と GuardDuty のエージェントを置ける | 置けない。ADOT の Lambda レイヤーを使う |
| 脅威検知 | GuardDuty のランタイム監視 | GuardDuty の Lambda Protection(ネットワーク活動) |

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| メインの構成をそのまま使う | 常時かかる費用と VPC の構成が、要件に対して過剰になる |
| ECS Fargate + Aurora DSQL | VPC の外に出られないので、PrivateLink の VPC エンドポイントが 2 種要る。常時起動のタスクの費用も残り、DSQL の「使わないときは 0 にスケールする」利点が生きない |
| Lambda + RDS for PostgreSQL | Lambda を VPC の外に置くと RDS(`publicly_accessible = false`)に届かない。VPC に入れると VPC エンドポイントか NAT Gateway が要る |
| Lambda + DynamoDB | サーバーレスで安いが、PostgreSQL の題材にならない。このリポジトリは SQL の DB を扱う |

## 決定

**要件が緩い構成では、API は Lambda(Function URL)、DB は Aurora DSQL にする。**

判断の根拠:

1. **VPC が要らない。** Lambda を VPC の外に置けば、VPC エンドポイントも NAT Gateway もセキュリティグループも要らない。DSQL にはパブリックエンドポイントがあり、TLS と IAM のトークンで接続する。
2. **使わないときの費用が 0 に近い。** Lambda はリクエストと実行時間、DSQL は DPU とストレージに課金される。無料枠は毎月 10 万 DPU と 1 GB のストレージである(東京の単価は DPU $0.00001、ストレージ $0.40/GB・月)。RDS のインスタンスのような時間課金がない。
3. **Secrets Manager が要らない。** DSQL の認証は IAM のトークンのみで、パスワードの管理もローテーションもない。代わりに、トークンの有効期限(既定 15 分)と接続の上限(1 時間)を扱う。
4. **国内限定の条件がないので、パブリックエンドポイントを使える。** フロントエンドも CloudFront に置ける(ADR-0002)。

受け入れた不利益:

- 接続プールを実行環境の寿命に合わせられない。プールはモジュールスコープに置き、最大接続数を 1〜3、最大寿命を 55 分にする。公式の DSQL コネクタ(`pgxpool` 向け)がトークンの生成と更新を引き受ける。
- サイドカーの Collector と GuardDuty のランタイム監視は使えない。ADOT の Lambda レイヤーと Lambda Protection を使う(ADR-0003)。
- 認証の記録が CloudTrail に残りにくい。トークンの生成は手元の署名で、CloudTrail に記録されない。「誰が DB に接続したか」を監査で残す要件があるなら、この構成は向かない。
- 本番の DB の中身をログや別の保存先に残さない条件は、この構成でも守る。SQL と結果を CloudWatch Logs に出さない。

## 結果

- 費用は使った分だけになる。VPC エンドポイントの固定費(メインの構成では 9 種で月 $184.0)は消える。
- 接続は実行環境ごとに 1〜3 本である。同時実行が増えると接続も増えるので、DSQL の接続数の上限と Lambda の同時実行数の上限を合わせて決める。
- トークンは接続を開くたびに作る。15 分で切れるが、開いた接続は 1 時間まで使える。
- DB の中身を調べるときは、手元からパブリックエンドポイントへ psql で接続し、トークンを発行する。本番データを扱うなら、結果をログに残さない決まりはメインの構成と同じく守る。
- 2026-12-30 追記:本番データを扱うなら、結果をログに残さないことに加えて、Slack などにも貼らない決まりはメインの構成と同じく守る。
- 参考:[Aurora DSQL の料金](https://aws.amazon.com/rds/aurora/dsql/pricing/)、[Aurora DSQL の認証トークン](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/SECTION_authentication-token.html)、[Aurora DSQL に PrivateLink で接続する](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/privatelink-managing-clusters.html)、[Aurora DSQL の接続プールの戦略(AWS のブログ)](https://aws.amazon.com/blogs/database/connection-pooling-strategies-in-amazon-aurora-dsql/)、[Aurora DSQL の Go 向けコネクタ](https://github.com/awslabs/aurora-dsql-connectors/blob/main/go/pgx/README.md)、[AWS Lambda の料金](https://aws.amazon.com/lambda/pricing/)
