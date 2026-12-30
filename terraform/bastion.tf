# 踏み台: DB の中身を調べるときだけ作る(var.bastion_enabled)。
# プライベートサブネットに置き、パブリック IP を付けない。インバウンドのルールも
# 置かない。手元からは SSM Session Manager のポート転送でつなぐ。
resource "aws_instance" "bastion" {
  count = local.bastion_count

  ami                         = data.aws_ssm_parameter.al2023.value
  instance_type               = "t4g.nano"
  subnet_id                   = aws_subnet.private[local.az_names[0]].id
  vpc_security_group_ids      = [aws_security_group.bastion.id]
  iam_instance_profile        = aws_iam_instance_profile.bastion.name
  associate_public_ip_address = false

  metadata_options {
    http_tokens = "required"
  }

  tags = {
    Name = "${local.name}-bastion"
  }
}
