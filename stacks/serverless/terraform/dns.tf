# Route 53 で登録したドメインのパブリックホストゾーン。
# Route 53 Domains でドメインを登録すると、同じ名前のホストゾーンが自動作成される。
data "aws_route53_zone" "this" {
  name         = var.domain_name
  private_zone = false
}

# CloudFront のエイリアス先のホストゾーン ID。CloudFront はグローバルサービスなので、
# どのディストリビューションでも同じ ID(Z2FDTNDATAQYW2)になる。
locals {
  cloudfront_hosted_zone_id = "Z2FDTNDATAQYW2"
}

# ドメインを CloudFront に向けるエイリアス A レコード。
resource "aws_route53_record" "cloudfront_a" {
  zone_id = data.aws_route53_zone.this.zone_id
  name    = var.domain_name
  type    = "A"

  alias {
    name                   = aws_cloudfront_distribution.this.domain_name
    zone_id                = local.cloudfront_hosted_zone_id
    evaluate_target_health = false
  }
}

# IPv6 でも届くようにエイリアス AAAA レコードも置く。
resource "aws_route53_record" "cloudfront_aaaa" {
  zone_id = data.aws_route53_zone.this.zone_id
  name    = var.domain_name
  type    = "AAAA"

  alias {
    name                   = aws_cloudfront_distribution.this.domain_name
    zone_id                = local.cloudfront_hosted_zone_id
    evaluate_target_health = false
  }
}
