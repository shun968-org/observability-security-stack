# Route 53 で登録したドメインのパブリックホストゾーン。
# Route 53 Domains でドメインを登録すると、同じ名前のホストゾーンが自動作成される。
data "aws_route53_zone" "this" {
  name         = var.domain_name
  private_zone = false
}

# ドメインを ALB に向けるエイリアス A レコード。
# A レコードの値を ALB の DNS 名ではなく、ALB のエイリアスで指定する。
resource "aws_route53_record" "alb" {
  zone_id = data.aws_route53_zone.this.zone_id
  name    = var.domain_name
  type    = "A"

  alias {
    name                   = aws_lb.this.dns_name
    zone_id                = aws_lb.this.zone_id
    evaluate_target_health = true
  }
}
