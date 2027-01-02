# ADR-0008: データベースに Amazon RDS for PostgreSQL を使う

- ステータス: 採用
- 日付: 2026-12-29
- 関連: [ADR-0004](0004-keep-containers-private-and-use-vpc-endpoints.md)、[ADR-0007](0007-use-ecs-fargate-instead-of-lambda.md)、[ADR-0009](0009-investigate-database-via-ssm-port-forwarding.md)、[database.md](../database.md)(データベース)、[network.md](../network.md)(プライベートサブネットから送る経路、セキュリティグループ)、[verification.md](../verification.md)(検証 V11、V12)

## コンテキスト

本番の API は、ほぼ何らかのデータベースを使う。
注文を保存する先として、データベースを置く。

データベースにも、次の要件を当てはめる。

- タスクと同じく、インターネットに露出させない。プライベートサブネットに置き、セキュリティグループでタスクからの接続だけを許可する(ADR-0004)。
- タスクはプライベートサブネットにあり、外への通信は VPC エンドポイントだけである。データベースへの接続で、余分なエンドポイントは最小限にしたい。
- 本番を想定し、暗号化とバックアップを取る。本番は 2 つの AZ にまたがる Multi-AZ、検証は費用を抑えて Single-AZ にする。
- 監視の題材にする。DB のメトリクスは CloudWatch、ログは CloudWatch Logs、アプリの DB のスパンは OpenTelemetry で取る。
- 接続を使い回せる。ECS のタスクは常時動くので、DB への接続をプールして使い回せる(ADR-0007)。

パスワードの管理とローテーションをどうするかも決める。
Secrets Manager のシークレットの料金は 1 つ月 $0.40 で、微々たるものである。
ただし、タスクから Secrets Manager を読むには、インターフェース型の VPC エンドポイントが 1 種要る(2 AZ で月 $20.44)。
判断の分かれ目は、このエンドポイントの費用と、IAM 認証の制約である。

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| アプリは IAM 認証で接続し、パスワードを持たない | シークレットの料金もエンドポイントも要らないが、IAM 認証は DB インスタンスに 300〜1000 MiB の追加メモリが要る。db.t4g.micro(1 GiB)では足りない恐れがある。CloudTrail はトークンの発行を記録せず、認証の記録が残りにくい。カスタムの Route 53 の DNS 名も使えない |
| Secrets Manager を使わず、パスワードを Terraform や環境変数で渡す | ローテーションできない。取得の記録も残らない。本番で使えない |
| Aurora PostgreSQL(Serverless v2) | 最小 0.5 ACU で月 $54.75 から(東京、$0.15/ACU・時間)。検証には高い。RDS と同じ PostgreSQL なので、必要になれば後で移せる |
| DynamoDB | サーバーレスで安いが、SQL の計装(`database/sql`)と接続プール、セキュリティグループ、サブネットグループの運用を題材にできない |
| ECS で PostgreSQL を自前で動かす | バックアップ、版の更新、可用性を自分で見ることになる。基準 6 に反する |

## 決定

**データベースは Amazon RDS for PostgreSQL を、プライベートサブネット(2 つの AZ のサブネットグループ)に置く。パブリックアクセスは無効にし、保存時は暗号化し、自動バックアップを取る。本番は Multi-AZ、検証は Single-AZ にする。アプリは Secrets Manager に置いたパスワードで接続し、パスワードを定期的に入れ替える。マスターユーザーのパスワードは RDS に管理させる。セキュリティグループは、タスクのセキュリティグループからの 5432 だけを許可する。**

判断の根拠:

1. **本番で最も一般的なリレーショナルデータベースである。** 接続プール、セキュリティグループ、サブネットグループの運用を本番想定で作れる。
2. **Secrets Manager のシークレット料金は外す理由にならない。** 月 $0.40 である。パスワードを Secrets Manager で管理すれば、ローテーションを仕組みに任せられ、取得は CloudTrail に記録される。
3. **パスワード認証なので、ドライバやライブラリを選ばず、IAM 認証の制約も受けない。** DB インスタンスの追加メモリも要らない。
4. **メトリクスとログを CloudWatch で見られる。** RDS のメトリクスは CloudWatch に自動で出る。DB のログは CloudWatch Logs にエクスポートできる。AMG の同じ画面で見られる。
5. **OpenTelemetry で DB のスパンを取れる。** `database/sql` の計装(`otelsql`)で、SQL のスパンを API のトレースの中に入れられる。

## 結果

- 費用は東京リージョン、2026-12-18 公開の AWS Price List による。db.t4g.micro、gp3 20 GB で、Single-AZ は月約 $21.0($18.25 + $2.76)、Multi-AZ は月約 $42.0($36.50 + $5.52)。
- Secrets Manager のインターフェース型エンドポイントを 1 種足す。2 AZ で月 $20.44(1 AZ なら $10.22)。シークレットは月 $0.40。ローテーションの Lambda の実行料金は小さい。固定費はインターフェース型 6 種 × 2 AZ で月約 $122.6 になる。
- NAT Gateway(2 AZ、月約 $97.8)との差は月約 $24.8 に広がった。データの単価の差($0.062 と $0.01/GB)から、月約 480 GB を超えるとエンドポイントのほうが安くなる。
- タスクロールに `secretsmanager:GetSecretValue` を付ける。シークレットをカスタマー管理キーで暗号化する場合は `kms:Decrypt` も付ける。
- ローテーションは Secrets Manager のローテーション(PostgreSQL のテンプレート)を使う。ローテーション用の Lambda は RDS と同じ VPC のプライベートサブネットに置き、セキュリティグループで DB の 5432 を許可する。Lambda から Secrets Manager API へは、タスクと同じエンドポイントを通る。間隔は 30 日を例にする。
- ローテーション中も、アプリは接続済みのコネクションを使い続ける。新しい接続は新しいパスワードで行う。アプリはパスワードを一定時間で読み直すか、認証に失敗したときに再取得する。
- マスターユーザーのパスワードは RDS が管理し、Secrets Manager で 7 日ごとに自動で入れ替える。アプリは使わない。
- タスクごとに接続プールを持つ。タスクを増やすと接続数が増えるので、`max_connections` とプールの上限を決める。RDS Proxy は使わない。必要になったら別の ADR で決める。
- タスクのセキュリティグループに、DB のセキュリティグループへの 5432 の外向きルールを足す。DB のセキュリティグループは、タスクとローテーションの Lambda からの 5432 だけを許可する。DB からの外向きのルールは要らない。
- DB のスパンには SQL の文が入る。個人情報を含む値は属性に残さないようにする。
- 検証項目 V11 で、DB のスパン、RDS のメトリクス、RDS のログが AMG で見えることを確かめる。V12 で、パスワードをローテーションした後も接続できることを確かめる。Secrets Manager のエンドポイント、ローテーションの Lambda、`otelsql` の計装は未検証である。
- 2026-12-30 追記:DB の中身を調べる踏み台(SSM Session Manager のポート転送)のために、SSM のエンドポイント 3 種も足した(ADR-0009)。固定費はインターフェース型 9 種 × 2 AZ で月約 $184.0、NAT Gateway との差は月約 $86.1、損益分岐は月約 1.7 TB になる。
- 2026-12-30 追記:Aurora DSQL を選ばない理由は、[database.md の「データベースに RDS を使う理由(Aurora DSQL にしない理由)」](../database.md#データベースに-rds-を使う理由aurora-dsql-にしない理由)に書いた。PrivateLink のエンドポイントが 2 種要り、認証は IAM トークンのみ(CloudTrail に残らない)、セキュリティグループを持たず、Multi-AZ の選択肢がない。エンドポイント込みの費用は月約 $48.9 で、RDS の月約 $41.4 より高い。
- 2027-01-01 追記:実装は起動時に 1 回しかパスワードを読んでおらず、上の「読み直すか、再取得する」を満たしていなかった。新しい接続を張る直前に Secrets Manager から読み直すように直した(`pgxpool` の `BeforeConnect`)。接続のたびに Secrets Manager の API を 1 回呼ぶ。Secrets Manager に届かない間は新しい接続を張れないが、既存の接続は使い続けられる。AWS での再検証は V12 で行う。
- 2027-01-02 追記:AWS で再検証し、ローテーションの後もタスクを再起動せずに新しい接続を張れることを確かめた(V12 合格)。RDS のメトリクスとログが AMG で見えることも確かめた(V11 合格)。
- 参考:[Amazon RDS の料金(PostgreSQL)](https://aws.amazon.com/rds/postgresql/pricing/)、[AWS Secrets Manager の料金](https://aws.amazon.com/secrets-manager/pricing/)、[Secrets Manager のローテーション](https://docs.aws.amazon.com/secretsmanager/latest/userguide/rotating-secrets.html)、[ローテーションのテンプレート](https://docs.aws.amazon.com/secretsmanager/latest/userguide/reference_available-rotation-templates.html)、[RDS のマスターユーザーのパスワードを Secrets Manager で管理する](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/rds-secrets-manager.html)、[PostgreSQL のログを CloudWatch Logs に出力する](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/USER_LogAccess.Concepts.PostgreSQL.html)、[Multi-AZ](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/Concepts.MultiAZ.html)、[otelsql](https://pkg.go.dev/go.opentelemetry.io/contrib/instrumentation/database/sql/otelsql)
