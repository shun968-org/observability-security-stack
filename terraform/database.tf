# DB サブネットグループ: RDS に「DB を置いてよいサブネットの集合」を伝える。
# プライベートサブネットだけを指定する。
resource "aws_db_subnet_group" "this" {
  name_prefix = "${local.name}-"
  subnet_ids  = [for subnet in aws_subnet.private : subnet.id]

  tags = {
    Name = local.name
  }
}

# DB のパラメータグループ。タイムゾーンを UTC に固定する。
# RDS の既定も UTC だが、明示しておく。
resource "aws_db_parameter_group" "this" {
  name_prefix = "${local.name}-"
  family      = "postgres${var.db_engine_version}"
  description = "RDS PostgreSQL parameters (UTC)"

  parameter {
    name  = "timezone"
    value = "UTC"
  }

  tags = {
    Name = local.name
  }
}

resource "aws_db_instance" "this" {
  identifier_prefix = "${local.name}-"

  engine         = "postgres"
  engine_version = var.db_engine_version
  instance_class = var.db_instance_class

  allocated_storage = 20
  storage_type      = "gp3"
  storage_encrypted = true

  db_name  = "orders"
  username = "postgres"

  # マスターパスワードを RDS に生成させ、Secrets Manager に保管させる。
  # パスワードをコードにも変数にも state にも残さず、RDS が 7 日ごとに入れ替える。
  manage_master_user_password = true

  multi_az = var.multi_az

  db_subnet_group_name   = aws_db_subnet_group.this.name
  parameter_group_name   = aws_db_parameter_group.this.name
  vpc_security_group_ids = [aws_security_group.db.id]
  publicly_accessible    = false

  # DB のログを CloudWatch Logs に出力する。AWS のサービスの中で行われ、
  # タスクの VPC エンドポイントの経路は使わない。
  enabled_cloudwatch_logs_exports = ["postgresql"]

  backup_retention_period = 7
  apply_immediately       = true

  # --- 以下は検証用の設定。本番では逆にする。 ---
  # destroy 時に最終スナップショットを取らず、削除保護も付けない。
  skip_final_snapshot = true
  deletion_protection = false
}
