# ADR-0009: 本番 DB の中身はログに出さず、SSM Session Manager のポート転送で調べる

- ステータス: 採用
- 日付: 2026-12-29
- 関連: [ADR-0004](0004-keep-containers-private-and-use-vpc-endpoints.md)、[ADR-0008](0008-use-rds-for-postgresql-in-private-subnets.md)、[database.md](../database.md)(DB の中身を調べるときの接続)、[verification.md](../verification.md)(検証 V13)

## コンテキスト

障害の調査やデータの確認で、DB クライアント(psql など)から DB の中身を見る必要がある。本番を想定する以上、この経路は用意しておく。
DB はプライベートサブネットにあり、インターネットから届かない(ADR-0004)。手元の PC からは直接つながらない。

経路を選ぶときに、次の 2 つは譲れない。

- **本番の DB の中身をログに残さない。** CloudWatch Logs、S3、セッションの記録など、どこにも残さない。見えた内容は手元の画面にだけ出す。
- **公開する面を増やさない。** インターネットから届くのは ALB だけのままにする(ADR-0004)。

手段を選ぶときは、出力や記録がどこに保存されるかを先に確かめる。
ECS Fargate のタスクの標準出力が CloudWatch Logs に書かれることを見落とし、一時的な ECS タスクの結果を CloudWatch Logs で見る案を最初に選んでいた。
この順で確かめることを、[design.md の「譲れない条件」](../design.md#譲れない条件)に書いた。

### 検討した選択肢

| 案 | 却下理由 |
| --- | --- |
| 一時的な ECS タスク(RunTask)で psql を実行し、結果を CloudWatch Logs で見る | Fargate のタスクの標準出力は CloudWatch Logs に書かれる。DB の中身がログに残るため使えない |
| ECS Exec で API のタスクに入り、コンテナの中から psql を使う | 本番のタスクにシェルで入れるのは事故につながりやすい。コンテナに psql を入れる必要もある |
| パブリックサブネットに踏み台 EC2 を置き、接続元 IP を SG で絞って SSH する | 公開 IP を持つ。SG の誤り 1 つで露出する。ADR-0004 に反する。OS のパッチ当てと鍵の管理が要る |
| Client VPN などで VPC に接続し、手元から直接つなぐ | 利用者と時間の課金で、検証には高い。VPC への経路を常に開けておく |
| プライベートサブネットに踏み台 EC2 を置き、SSM Session Manager のポート転送でつなぐ | — |

## 決定

**プライベートサブネットに踏み台用の EC2(パブリック IP なし)を置き、SSM Session Manager のポート転送(`AWS-StartPortForwardingSessionToRemoteHost`)で、手元の psql から DB に接続する。DB の中身は手元の画面にだけ出し、CloudWatch Logs や S3 には書かない。DB のユーザーは読み取り専用にする。**

判断の根拠:

1. **DB の中身がログに残らない。** ポート転送はトンネルで、psql の入出力は手元のターミナルと DB の間だけで行われる。CloudWatch Logs には書かない。
2. **公開する面が増えない。** 踏み台にパブリック IP は付けず、インバウンドのルールも置かない。SSM のエージェントから外へつなぐだけである(ADR-0004)。
3. **IAM で制御できる。** だれがいつ接続したかは、SSM のセッション履歴と CloudTrail に残る。
4. **対話的に使える。** 手元の psql から、クエリを試しながら調べられる。

## 結果

- SSM のインターフェース型エンドポイント 3 種(`ssm`、`ssmmessages`、`ec2messages`)が要る。2 AZ で月約 $61.3(1 AZ で約 $30.7)増える。固定費はインターフェース型 9 種 × 2 AZ で月約 $184.0 になる。
- NAT Gateway(2 AZ、月約 $97.8)との差は月約 $86.1 に広がる。データの単価の差($0.062 と $0.01/GB)から、月約 1.7 TB を超えるとエンドポイントのほうが安くなる。
- 踏み台の EC2 は、プライベートサブネットに置き、パブリック IP を付けない。セキュリティグループはインバウンドなし。OS のパッチ当てが要る。
- DB のセキュリティグループは、踏み台のセキュリティグループからの 5432 だけを追加で許可する。
- SSM のセッションログ(CloudWatch Logs や S3)は、ポート転送のデータを記録しない設定にする。記録されるのがセッションの開始と終了だけかを V13 で確かめる。
- 手元のクエリの履歴(`~/.psql_history`)にクエリは残るが、結果は残らない。結果を Slack などに貼らないことを運用の決まりにする。
- 検証環境(本番以外)なら、一時的な ECS タスクの結果を CloudWatch Logs で見る方法も使える。本番の DB の中身には使わない。
- 検証項目 V13 で、ポート転送で手元の psql から DB に接続でき、DB の中身が CloudWatch Logs に記録されないことを確かめる。
- 2027-01-02 追記:SSM のエンドポイント 3 種は踏み台への接続にしか使わないので、踏み台と同じ変数(`bastion_enabled`)で作る・消すを切り替えるようにした。踏み台を出していない間は、月約 $61.3(2 AZ)がかからない。インターフェース型エンドポイントの固定費は、SES の分を足した 7 種 × 2 AZ で月約 $143.1 になる。踏み台を使うときは、エンドポイントができるまで数分待つ。
- 参考:[Systems Manager Session Manager(ポート転送)](https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-sessions.html)、[Session Manager の VPC エンドポイント](https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-private-link.html)、[Amazon ECS Exec](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/ecs-exec.html)、[AWS Client VPN の料金](https://aws.amazon.com/vpn/pricing/)
