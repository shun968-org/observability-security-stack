# 踏み台の AMI。Amazon Linux 2023 の arm64 版の最新を使う(Graviton の t4g.nano 用)。
# 標準の AL2023 AMI には SSM Agent が最初から入っている。
# 公開パラメータは暗号化されていないため、insecure_value で plan に値を表示できる。
data "aws_ssm_parameter" "al2023" {
  name = "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-arm64"
}

# 踏み台: DB の中身を調べるときだけ作る(var.bastion_enabled)。
# プライベートサブネットに置き、パブリック IP を付けない。インバウンドのルールも
# 置かない。手元からは SSM Session Manager のポート転送でつなぐ。
#
# 不要なときは bastion_enabled = false にして apply し、インスタンスを消す。
# インスタンスを停止(stop)しただけでは、ルートボリュームの EBS の料金が残る。
# 消せば料金は 0 になる(セキュリティグループと IAM ロールは無料)。
# 踏み台だけが使う SSM の VPC エンドポイント 3 種も、同じ変数で一緒に消える。
resource "aws_instance" "bastion" {
  count = local.bastion_count

  ami                         = data.aws_ssm_parameter.al2023.insecure_value
  instance_type               = "t4g.nano"
  subnet_id                   = aws_subnet.private[local.az_names[0]].id
  vpc_security_group_ids      = [aws_security_group.bastion.id]
  iam_instance_profile        = aws_iam_instance_profile.bastion.name
  associate_public_ip_address = false

  # IMDSv2 を必須にする。トークンなしでメタデータを読む IMDSv1 を無効にする。
  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 1
  }

  # ルートボリュームを暗号化する。
  root_block_device {
    encrypted = true
  }

  tags = {
    Name = "${local.name}-bastion"
  }

  # 起動直後に SSM Agent が Systems Manager に登録できるよう、
  # 権限と経路が先にそろっていることを保証する。
  depends_on = [
    aws_iam_role_policy_attachment.bastion_ssm,
    aws_vpc_security_group_egress_rule.bastion_to_endpoints,
    aws_vpc_security_group_ingress_rule.endpoints_from_bastion,
    aws_vpc_endpoint.interface,
  ]
}
