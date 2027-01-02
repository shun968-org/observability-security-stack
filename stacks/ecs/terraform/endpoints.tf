# インターフェース型 VPC エンドポイント。
# タスクと踏み台、ローテーションの Lambda は、ここを通してだけ AWS のサービスへ出る。
# サービスごとに、2 つの AZ のプライベートサブネットに 1 つずつ置く。
# SSM の 3 種は、踏み台を使うとき(bastion_enabled = true)だけ作る(locals.tf を参照)。
resource "aws_vpc_endpoint" "interface" {
  for_each = local.interface_endpoints

  vpc_id              = aws_vpc.this.id
  service_name        = "com.amazonaws.${data.aws_region.current.region}.${each.key}"
  vpc_endpoint_type   = "Interface"
  subnet_ids          = [for subnet in aws_subnet.private : subnet.id]
  security_group_ids  = [aws_security_group.endpoints.id]
  private_dns_enabled = true

  tags = {
    Name = "${local.name}-${each.key}"
  }
}

# S3 のゲートウェイ型 VPC エンドポイント。
# 指定したルートテーブルに S3 宛ての経路(プレフィックスリスト)が追加され、
# NAT Gateway を通らずに S3 へ届くようになる。ゲートウェイ型は無料である。
resource "aws_vpc_endpoint" "s3" {
  vpc_id            = aws_vpc.this.id
  service_name      = "com.amazonaws.${data.aws_region.current.region}.s3"
  vpc_endpoint_type = "Gateway"
  route_table_ids   = [aws_route_table.private.id]

  tags = {
    Name = "${local.name}-s3"
  }
}
