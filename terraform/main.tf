# 利用できる AZ はアカウントによって異なるため、data source で取得する。
data "aws_availability_zones" "available" {
  state = "available"
}

data "aws_caller_identity" "current" {}

data "aws_region" "current" {}

# S3 のゲートウェイ型 VPC エンドポイントの宛先として、S3 の IP 範囲を指定する。
# タスクのセキュリティグループのアウトバウンドに使う。
data "aws_ec2_managed_prefix_list" "s3" {
  name = "com.amazonaws.${data.aws_region.current.region}.s3"
}

# 踏み台の AMI。Amazon Linux 2023 の arm64 版の最新を使う(Graviton の t4g.nano 用)。
data "aws_ssm_parameter" "al2023" {
  name = "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-arm64"
}
