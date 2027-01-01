# Aurora DSQL のクラスタ(パブリックエンドポイント)。VPC は置かない(ADR-0001)。
# 接続は IAM のトークンで認証し、TLS が必須である。Secrets Manager は使わない。
resource "aws_dsql_cluster" "this" {
  # 検証が終わったら terraform destroy で消せるように、削除保護は無効にする(ADR-0001)。
  deletion_protection_enabled = false

  tags = {
    Name = local.name
  }
}
