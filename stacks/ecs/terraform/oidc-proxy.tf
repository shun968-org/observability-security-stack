# ALB の公開鍵だけを取得できるプロキシ。
#
# アプリは ALB が付ける x-amzn-oidc-data の署名を検証する(ADR-0013)。ALB の公開鍵は
# https://public-keys.auth.elb.<region>.amazonaws.com/<kid> で配られるが、VPC エンドポイントが
# なく、インターネットへ出られないタスク(ADR-0004)からは届かない。
#
# そこでパブリックサブネットに小さなインスタンスを 1 台置き、Squid で公開鍵のホスト宛ての
# CONNECT だけを通す。タスクは OIDC_KEYS_PROXY でこのインスタンスを通して鍵を取りに行く。
# ほかの宛先へはプロキシを通さない。インバウンドはタスクのセキュリティグループからだけである。

locals {
  oidc_keys_host  = "public-keys.auth.elb.${data.aws_region.current.region}.amazonaws.com"
  oidc_keys_url   = "https://${local.oidc_keys_host}/"
  oidc_proxy_port = 3128
}

resource "aws_instance" "oidc_proxy" {
  ami                         = data.aws_ssm_parameter.al2023.insecure_value
  instance_type               = var.oidc_proxy_instance_type
  subnet_id                   = aws_subnet.public[local.az_names[0]].id
  vpc_security_group_ids      = [aws_security_group.oidc_proxy.id]
  associate_public_ip_address = true

  # user_data を変えたらインスタンスを作り直す(停止・起動だけでは cloud-init が再実行されない)。
  user_data_replace_on_change = true

  # 起動時に Squid を入れ、公開鍵のホスト宛ての CONNECT だけを許可する設定にする。
  # 設定ファイルはパッケージを入れたあとに書く(パッケージ付属の既定の設定に上書きされないように)。
  # t4g.nano(メモリ 0.5 GB)では dnf install が OOM で止まるため、先に 1 GB のスワップを作る。
  user_data = <<-EOT
    #cloud-config
    runcmd:
      - |
        if [ ! -f /swapfile ]; then
          fallocate -l 1G /swapfile || dd if=/dev/zero of=/swapfile bs=1M count=1024
          chmod 600 /swapfile
          mkswap /swapfile
          swapon /swapfile
        fi
      - dnf install -y squid
      - |
        cat > /etc/squid/squid.conf <<'EOF'
        http_port ${local.oidc_proxy_port}
        acl SSL_ports port 443
        acl Safe_ports port 443
        acl oidc_keys dstdomain ${local.oidc_keys_host}
        http_access deny !Safe_ports
        http_access deny CONNECT !SSL_ports
        http_access allow oidc_keys
        http_access deny all
        cache deny all
        EOF
      - systemctl enable --now squid
  EOT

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
    Name = "${local.name}-oidc-proxy"
  }

  # IGW へのルートができてから作る。
  depends_on = [aws_route_table_association.public]
}
