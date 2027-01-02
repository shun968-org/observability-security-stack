# ADR-0001: サーバーレスで国内限定を守る構成では Lambda と Aurora DSQL を使う

- ステータス: 採用
- 日付: 2026-12-30
- 関連: ecs 構成の ADR-0004、ADR-0007、ADR-0008、serverless 構成の ADR-0001(国内限定の条件を外した構成)、[ADR-0002](0002-serve-frontend-from-s3-without-cloudfront.md)、[ADR-0003](0003-use-api-gateway-as-api-entry.md)、[ADR-0004](0004-send-lambda-telemetry-with-adot-layer.md)、[design.md](../design.md)(serverless-jp 構成)

## コンテキスト

ecs 構成(stacks/ecs)は、「通信の経路と処理の場所を国内に限定する」「実行環境を VPC のプライベートサブネットに置き、外への通信を VPC エンドポイントだけにする」という条件の下で決めた(ADR-0004、ADR-0007、ADR-0008)。
その結果、9 種の VPC エンドポイント(月 $184.0)と常時起動のタスク(最低月 $11.25)を置く、VPC ありきの構成になっている。

国内限定の要件と、VPC を置くことは同義ではない。
要件の本体は「利用者からの経路と、TLS の終端・処理の場所が国内にあること」である。
Lambda を VPC の外の東京リージョンで動かし、Aurora DSQL の東京リージョンのパブリックエンドポイントに接続すれば、経路と処理は国内のまま、VPC も VPC エンドポイントも要らない。
serverless 構成は同じ部品(Lambda、DSQL)で国内限定の条件を外して CloudFront を使った。このリポジトリは、CloudFront を外して国内限定を守る(ADR-0002)。

| 観点 | ECS Fargate + RDS(ecs 構成) | Lambda + Aurora DSQL(serverless-jp 構成) |
| --- | --- | --- |
| 国内限定 | 満たす(東京の ALB、VPC 内) | 満たす(Lambda も DSQL のエンドポイントも東京リージョン) |
| 常時かかる費用 | タスク、ALB、VPC エンドポイントで月 $240 を超える | ほぼ 0。使った分だけ |
| VPC | 要る(プライベートサブネット、セキュリティグループ) | 要らない |
| DB の認証 | Secrets Manager のパスワード。ローテーションの Lambda が要る | IAM のトークンのみ。Secrets Manager が要らない |
| DB の接続 | タスクが接続を使い回す | 実行環境ごとにプールをモジュールスコープに置く。接続は最長 1 時間 |
| サイドカー | Collector と GuardDuty のエージェントを置ける | 置けない。ADOT の Lambda レイヤーを使う |
| 脅威検知 | GuardDuty のランタイム監視 | GuardDuty の Lambda Protection(ネットワーク活動) |

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| ecs 構成をそのまま使う | 国内限定は守れるが、常時かかる費用と VPC の構成が、VPC のない構成でも国内限定を守れる以上は過剰になる |
| serverless 構成をそのまま使う | CloudFront が経路と処理の場所を国内に固定できず、国内限定を満たさない(ecs 構成の ADR-0006) |
| ECS Fargate + Aurora DSQL | タスクの常時費用が残る。DSQL には VPC からは PrivateLink のエンドポイントが 2 種要り、「使わないときは 0 にスケールする」利点が生きない |
| Lambda + RDS for PostgreSQL | Lambda を VPC の外に置くと RDS(`publicly_accessible = false`)に届かない。VPC に入れると VPC エンドポイントか NAT Gateway が要る |
| Lambda + DynamoDB | サーバーレスで安いが、PostgreSQL の題材にならない。このリポジトリは SQL の DB を扱う |

## 決定

**serverless-jp 構成では、API は Lambda、DB は Aurora DSQL にする。Lambda は VPC の外の東京リージョンに置き、DSQL の東京リージョンのパブリックエンドポイントに TLS と IAM のトークンで接続する。**

判断の根拠:

1. **国内限定を VPC なしで守れる。** Lambda の実行と DSQL のエンドポイントは東京リージョンにあり、利用者からのリクエストと TLS の終端、DB への経路が国内で完結する。VPC エンドポイントも NAT Gateway もセキュリティグループも要らない。
2. **使わないときの費用が 0 に近い。** Lambda はリクエストと実行時間、DSQL は DPU とストレージに課金される。無料枠は毎月 10 万 DPU と 1 GB のストレージである(東京の単価は DPU $0.00001、ストレージ $0.40/GB・月)。RDS のインスタンスのような時間課金がない。
3. **Secrets Manager が要らない。** DSQL の認証は IAM のトークンのみで、パスワードの管理もローテーションもない。代わりに、トークンの有効期限(既定 15 分)と接続の上限(1 時間)を扱う。
4. **ecs 構成の VPC 関連の固定費だけを取り除ける。** 国内限定と、テレメトリをリージョンの外に出さない条件は、どちらも東京リージョンのマネージドサービスだけで守れる。

受け入れた不利益:

- DB のエンドポイントはインターネットに公開される。IAM のトークン認証と TLS が必須なので実質の保護はあるが、「エンドポイント自体を非公開にする」要件があるならserverless-jp 構成は向かない。
- 接続プールを実行環境の寿命に合わせられない。プールはモジュールスコープに置き、最大接続数を 1〜3、最大寿命を 55 分にする。公式の DSQL コネクタ(`pgxpool` 向け)がトークンの生成と更新を引き受ける。
- サイドカーの Collector と GuardDuty のランタイム監視は使えない。ADOT の Lambda レイヤーと Lambda Protection を使う(ADR-0004)。
- 認証の記録が CloudTrail に残りにくい。トークンの生成は手元の署名で、CloudTrail に記録されない。「誰が DB に接続したか」を監査で残す要件があるなら、serverless-jp 構成は向かない。
- 本番の DB の中身をログや別の保存先に残さない条件は、serverless-jp 構成でも守る。SQL と結果を CloudWatch Logs に出さない。

## 結果

- 国内限定を、VPC と VPC エンドポイントなしで守れる。取り除けたのは ecs 構成の固定費の大半(VPC エンドポイント 9 種で月 $184.0、Fargate タスク、ALB)である。
- 接続は実行環境ごとに 1〜3 本である。同時実行が増えると接続も増えるので、DSQL の接続数の上限と Lambda の同時実行数の上限を合わせて決める。
- トークンは接続を開くたびに作る。15 分で切れるが、開いた接続は 1 時間まで使える。
- DB の中身を調べるときは、手元からパブリックエンドポイントへ psql で接続し、トークンを発行する。本番データを扱うなら、結果をログに残さない決まりは ecs 構成と同じく守る。
- 2026-12-30 追記:本番データを扱うなら、結果をログに残さないことに加えて、Slack などにも貼らない決まりは ecs 構成と同じく守る。
- 2027-01-01 追記:公式ドキュメントで、Aurora DSQL のクラスタエンドポイントは既定で公開されている("Your cluster endpoint is publicly accessible.")ことと、東京リージョンのサービスエンドポイントが `dsql.ap-northeast-1.api.aws`、クラスタエンドポイントが `<cluster-id>.dsql.ap-northeast-1.on.aws` の形式であることを確認した。国内限定はエンドポイントのリージョン(東京)で守る。PrivateLink はインターフェースエンドポイントが 2 種(管理用と接続用)必要で、VPC を置かないserverless-jp 構成では使わない。
- 2027-01-02 追記: 実装で、API の Lambda は admin ではなく専用の DB ロール `orders_api` で接続することにした。権限が `dsql:DbConnect` だけになり、スキーマを変えられない。公式ドキュメントに "Use `dsql:DbConnect` if you're using a custom database role."([Authentication and authorization](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/authentication-authorization.html))とある。ロールの作成と IAM ロールとの対応付けは、手元から admin で実行する `cmd/migrate` が行う。表は `app` スキーマに置く。
- 2027-01-02 追記: DSQL は楽観的な同時実行制御なので、同じ行への同時の書き込みは片方が SQLSTATE `40001` で失敗する。書き込みはトランザクションにまとめ、公式コネクタの `occretry` で全体をやり直す。
- 参考:[Aurora DSQL の料金](https://aws.amazon.com/rds/aurora/dsql/pricing/)、[Aurora DSQL の認証トークン](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/SECTION_authentication-token.html)、[Aurora DSQL に PrivateLink で接続する](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/privatelink-managing-clusters.html)、[Aurora DSQL の接続プールの戦略(AWS のブログ)](https://aws.amazon.com/blogs/database/connection-pooling-strategies-in-amazon-aurora-dsql/)、[Aurora DSQL の Go 向けコネクタ](https://github.com/awslabs/aurora-dsql-connectors/blob/main/go/pgx/README.md)、[AWS Lambda の料金](https://aws.amazon.com/lambda/pricing/)
