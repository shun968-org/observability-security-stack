# 通信の経路とセキュリティグループ

選定の全体と判断の基準は [design.md](design.md) にある。

## プライベートサブネットから送る経路

本番を想定し、タスクはパブリック IP を付けずにプライベートサブネットに置く。
外への通信は VPC エンドポイントだけで行い、NAT Gateway は置かない。
インターネットから届くのは ALB だけである。
判断は [ADR-0004](adr/0004-keep-containers-private-and-use-vpc-endpoints.md) に記録した。

| 経路 | 判定 | 理由 |
| --- | --- | --- |
| インターフェース型の VPC エンドポイント | 採用 | インターネットを通らず、決めた AWS のサービスにしか出られない。データの単価は NAT Gateway の約 6 分の 1 |
| NAT Gateway | 外す | インターネットの任意の宛先へ出られ、侵入されたときに持ち出しを止める地点がない。固定費はほぼ同じで、データの単価が高い |
| パブリックサブネットとパブリック IP | 外す | ALB と WAF を通らずにアプリと Collector へ直接届く。守りがセキュリティグループ 1 枚になる。何がまずいかは ADR-0004 に書いた |

置く VPC エンドポイントは次のとおりである。

| 用途 | エンドポイント | 種類 |
| --- | --- | --- |
| トレース | X-Ray(`com.amazonaws.ap-northeast-1.xray`) | インターフェース型 |
| メトリクス | AMP(`com.amazonaws.ap-northeast-1.aps-workspaces`) | インターフェース型 |
| ログ | CloudWatch Logs(`com.amazonaws.ap-northeast-1.logs`) | インターフェース型 |
| コンテナイメージの取得 | ECR(`ecr.api`、`ecr.dkr`) | インターフェース型 |
| イメージの本体の取得 | S3 | ゲートウェイ型(無料) |
| DB のパスワードの取得 | Secrets Manager(`secretsmanager`) | インターフェース型 |
| 踏み台への接続(SSM) | SSM(`ssm`、`ssmmessages`、`ec2messages`) | インターフェース型 |

ECR、S3、CloudWatch Logs のエンドポイントは、デプロイのときだけでなく、タスクが起動するたびに使う。

| タスクが起動する場面 | 例 |
| --- | --- |
| デプロイ | 新しい版に入れ替える |
| スケールアウト | 負荷が増えてタスクを足す |
| 障害からの自動復旧 | ヘルスチェックに失敗したタスクを、ECS が新しいタスクに置き換える |
| AWS の基盤の保守 | AWS が Fargate の基盤を更新するため、タスクを入れ替える |

Fargate は起動のたびにイメージを取る。デプロイの後にエンドポイントを外すと、
その後の自動復旧とスケールで新しいタスクが起動できなくなるため、常に置く。
CloudWatch Logs に届かない場合も、ログの送り先がないためタスクは起動しない。

ADOT Collector のイメージは、パブリックな ECR(`public.ecr.aws`)にある。
NAT Gateway がないため、タスクからは直接取れない。
ECR のプルスルーキャッシュで、自分のアカウントのプライベートな ECR に取り込み、そこから取る。
取り込みは ECR のサービスが行うため、タスクにインターネットへの経路は要らない(構築のときに確かめる)。

RDS for PostgreSQL は同じ VPC のプライベートサブネットに置くので、DB 自体へのエンドポイントは要らない(ADR-0008)。
タスクからは、DB のセキュリティグループで 5432 だけを許可する。
RDS のログの CloudWatch Logs へのエクスポートも AWS のサービスの中で行われ、タスクの経路は使わない。
アプリは Secrets Manager に置いたパスワードで接続するので、Secrets Manager のエンドポイントを 1 種足す(2 AZ で月 $20.44、1 AZ で $10.22)。
シークレットの料金は月 $0.40 で、外す理由にならない。パスワードのローテーションは Secrets Manager のローテーション(Lambda)で行う。
マスターユーザーのパスワードは RDS が管理し、7 日ごとに自動で入れ替える。アプリは使わない。

2 つの AZ に置くと、インターフェース型 9 種で固定費は月約 $184.0 になる(2026-12-14 発行の価格表による)。
NAT Gateway を 2 つの AZ に置く場合は月約 $97.8 で、差は月約 $86.1 である。
データの単価の差から、月約 1.7 TB を超えるとエンドポイントのほうが安くなる。

## セキュリティグループの設定

タスクをパブリックサブネットに置くと、守りはセキュリティグループ 1 枚だけになる。
プライベートサブネットに置けば、セキュリティグループを誤っても、インターネットからは届かない。
置き場所とセキュリティグループの組み合わせで、インターネットから届くかが決まる。

![セキュリティグループの付け方と通信の許可。赤い枠が 1 つのセキュリティグループで、ALB、タスク、DB、VPC エンドポイント、踏み台、ローテーションの Lambda に付く](images/security-groups.png)

図の元は [security-groups.drawio](images/security-groups.drawio) である。
赤い枠が 1 つのセキュリティグループで、ENI に付く(タスク、RDS、VPC エンドポイント、踏み台、ローテーションの Lambda、ALB)。
インバウンドとアウトバウンドで向きを分けて許可する通信を決め、送信元・送信先は IP ではなく相手のセキュリティグループで指定する。
許可した通信の返りは、ステートフルなので逆向きのルールがなくても通る。

| 置き場所 | セキュリティグループ | インターネットから |
| --- | --- | --- |
| パブリックサブネット、パブリック IP あり | 正しい | 届かない。ただし守りはセキュリティグループ 1 枚だけ |
| パブリックサブネット、パブリック IP あり | 誤り | **届く** |
| プライベートサブネット、パブリック IP なし | 正しい | 届かない。経路とセキュリティグループの 2 つで止まる |
| プライベートサブネット、パブリック IP なし | 誤り | 届かない。インターネットからの経路がない。VPC の中からは届く |

### 正しい設定

送り元は IP アドレスではなく、相手のセキュリティグループで指定する。
タスクが受けるのは ALB からのアプリのポートだけで、外へ出るのは VPC エンドポイントと S3 への HTTPS だけである。

```hcl
# ALB:インターネットから届くのはここだけ。HTTPS だけを受ける。
resource "aws_security_group" "alb" {
  name   = "orders-api-alb"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "alb_https" {
  security_group_id = aws_security_group.alb.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

resource "aws_vpc_security_group_egress_rule" "alb_to_task" {
  security_group_id            = aws_security_group.alb.id
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

# タスク:ALB からのアプリのポートだけを受ける。送り元は IP ではなく ALB のセキュリティグループで指定する。
# Collector の 4317、4318 は同じタスクの中(localhost)でしか使わないので、開けない。
resource "aws_security_group" "task" {
  name   = "orders-api-task"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "task_from_alb" {
  security_group_id            = aws_security_group.task.id
  referenced_security_group_id = aws_security_group.alb.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8080
}

# タスクから外へは、VPC エンドポイントと S3(ゲートウェイ型)への HTTPS だけ。
resource "aws_vpc_security_group_egress_rule" "task_to_endpoints" {
  security_group_id            = aws_security_group.task.id
  referenced_security_group_id = aws_security_group.endpoints.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_vpc_security_group_egress_rule" "task_to_s3" {
  security_group_id = aws_security_group.task.id
  prefix_list_id    = var.s3_prefix_list_id
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

# タスクから DB へは、PostgreSQL の 5432 だけ。送り先は DB のセキュリティグループで指定する。
resource "aws_vpc_security_group_egress_rule" "task_to_db" {
  security_group_id            = aws_security_group.task.id
  referenced_security_group_id = aws_security_group.db.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

# DB:RDS for PostgreSQL。プライベートサブネットに置き、タスクからの 5432 だけを受ける。
resource "aws_security_group" "db" {
  name   = "orders-db"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "db_from_task" {
  security_group_id            = aws_security_group.db.id
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

# パスワードを入れ替える Secrets Manager のローテーションの Lambda からも 5432 を許可する。
resource "aws_security_group" "rotation" {
  name   = "orders-db-rotation"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "db_from_rotation" {
  security_group_id            = aws_security_group.db.id
  referenced_security_group_id = aws_security_group.rotation.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "rotation_to_db" {
  security_group_id            = aws_security_group.rotation.id
  referenced_security_group_id = aws_security_group.db.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "rotation_to_endpoints" {
  security_group_id            = aws_security_group.rotation.id
  referenced_security_group_id = aws_security_group.endpoints.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

# DB の中身を調べる踏み台(SSM のポート転送)。インバウンドのルールは置かない。
resource "aws_security_group" "bastion" {
  name   = "orders-db-bastion"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "db_from_bastion" {
  security_group_id            = aws_security_group.db.id
  referenced_security_group_id = aws_security_group.bastion.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "bastion_to_db" {
  security_group_id            = aws_security_group.bastion.id
  referenced_security_group_id = aws_security_group.db.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "bastion_to_endpoints" {
  security_group_id            = aws_security_group.bastion.id
  referenced_security_group_id = aws_security_group.endpoints.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_db_instance" "orders" {
  identifier                      = "orders-db"
  engine                          = "postgres"
  instance_class                  = "db.t4g.micro"
  allocated_storage               = 20
  storage_type                    = "gp3"
  storage_encrypted               = true
  publicly_accessible             = false
  manage_master_user_password     = true # マスターのパスワードは RDS が Secrets Manager で管理し、7 日ごとにローテーションする
  db_subnet_group_name            = aws_db_subnet_group.private.name
  vpc_security_group_ids          = [aws_security_group.db.id]
  backup_retention_period         = 7
  skip_final_snapshot             = false
  multi_az                        = false # 本番は true。検証は費用を抑えて Single-AZ
}

# VPC エンドポイント:タスク、ローテーションの Lambda、踏み台からの HTTPS だけを受ける。
resource "aws_security_group" "endpoints" {
  name   = "orders-api-endpoints"
  vpc_id = var.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_from_task" {
  security_group_id            = aws_security_group.endpoints.id
  referenced_security_group_id = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_from_rotation" {
  security_group_id            = aws_security_group.endpoints.id
  referenced_security_group_id = aws_security_group.rotation.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

resource "aws_vpc_security_group_ingress_rule" "endpoints_from_bastion" {
  security_group_id            = aws_security_group.endpoints.id
  referenced_security_group_id = aws_security_group.bastion.id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

# ECS サービス:プライベートサブネットに置き、パブリック IP を付けない。
resource "aws_ecs_service" "api" {
  name            = "orders-api"
  cluster         = "orders"
  task_definition = "orders-api"
  desired_count   = 2
  launch_type     = "FARGATE"

  network_configuration {
    subnets          = var.private_subnet_ids
    security_groups  = [aws_security_group.task.id]
    assign_public_ip = false
  }
}
```

### 誤った設定

どれも Terraform としては正しく、`terraform validate` も通る。書いた時点では誤りに気づけない。

```hcl
resource "aws_security_group" "task" {
  name   = "orders-api-task"
  vpc_id = var.vpc_id
}

# 誤り 1:アプリのポートをインターネット全体に開けている。ALB と WAF を通らずに届く。
resource "aws_vpc_security_group_ingress_rule" "task_app_from_anywhere" {
  security_group_id = aws_security_group.task.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 8080
  to_port           = 8080
}

# 誤り 2:全ポートを開けている。Collector の 4317、4318 にも誰でも送り込める。
resource "aws_vpc_security_group_ingress_rule" "task_all_from_anywhere" {
  security_group_id = aws_security_group.task.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "-1"
}

# 誤り 3:外へはどこへでも出られる。侵入されたときに持ち出しを止められない。
resource "aws_vpc_security_group_egress_rule" "task_all_out" {
  security_group_id = aws_security_group.task.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "-1"
}

# 誤り 4:パブリックサブネットに置き、パブリック IP を付けている。上の誤りがそのままインターネットに公開される。
resource "aws_ecs_service" "api" {
  name            = "orders-api"
  cluster         = "orders"
  task_definition = "orders-api"
  desired_count   = 2
  launch_type     = "FARGATE"

  network_configuration {
    subnets          = var.public_subnet_ids
    security_groups  = [aws_security_group.task.id]
    assign_public_ip = true
  }
}
```

| 誤り | 何が起きるか |
| --- | --- |
| 1. アプリのポートを `0.0.0.0/0` に開ける | ALB と WAF を通らずにアプリへ届く。WAF の検査も ALB のログも通らない |
| 2. 全ポート(`ip_protocol = "-1"`)を `0.0.0.0/0` に開ける | Collector の 4317、4318 にも届き、誰でも偽のトレースやメトリクスを送り込める |
| 3. 外へ全部許可する | 侵入されたとき、インターネットの任意の宛先へ出られ、持ち出しを止められない |
| 4. パブリックサブネットに置き、`assign_public_ip = true` にする | 1〜3 の誤りが、そのままインターネットに公開される |
| 5. DB のセキュリティグループを `0.0.0.0/0` に開ける(または `publicly_accessible = true` にする) | VPC 内の任意のリソースから DB に届く。パブリックサブネットに置くとインターネットからも届く。DB の SG はタスクの SG からの 5432 だけを許可する |

- 例は Terraform 1.17.3、AWS provider 6.75.0 で `terraform validate` と `terraform fmt -check` が通ることを確かめた(2026-12-29)。実際の AWS には作っていない。
- `aws_security_group` で作ると、AWS が既定で付ける「外へ全部許可」のルールを Terraform が消す。外への通信は、必要なものを明示して足す。
- ルールは `aws_security_group` の中に書かず、`aws_vpc_security_group_ingress_rule` と `aws_vpc_security_group_egress_rule` で 1 つずつ書く。AWS provider の推奨の書き方である。

- GuardDuty のランタイム監視は、AWS の説明では、エージェントの自動管理を有効にすると、GuardDuty が専用の VPC エンドポイントを自動で作る。構築のときに確かめる。
- AMG から X-Ray、AMP、CloudWatch への問い合わせは、AWS のサービス同士の通信であり、VPC の経路は要らない。
