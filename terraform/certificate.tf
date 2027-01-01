# CloudFront に付ける ACM の証明書。CloudFront 用の証明書は us-east-1 で作る決まりなので、
# 別名 provider(us_east_1)を使う。DNS 検証で発行する。
# ドメインは Route 53 で登録し、同じ名前のパブリックホストゾーンがある前提である(dns.tf)。
resource "aws_acm_certificate" "this" {
  provider = aws.us_east_1

  domain_name       = var.domain_name
  validation_method = "DNS"

  lifecycle {
    create_before_destroy = true
  }

  tags = {
    Name = var.domain_name
  }
}

# 証明書の DNS 検証に使う CNAME を、ホストゾーンに自動で登録する。
# 証明書の自動更新でもこの CNAME が使われるため、消さずに残す。
resource "aws_route53_record" "certificate_validation" {
  for_each = {
    for dvo in aws_acm_certificate.this.domain_validation_options : dvo.domain_name => {
      name   = dvo.resource_record_name
      record = dvo.resource_record_value
      type   = dvo.resource_record_type
    }
  }

  zone_id         = data.aws_route53_zone.this.zone_id
  name            = each.value.name
  type            = each.value.type
  records         = [each.value.record]
  ttl             = 60
  allow_overwrite = true
}

# 検証が終わって証明書が発行されるまで待つ。
resource "aws_acm_certificate_validation" "this" {
  provider = aws.us_east_1

  certificate_arn         = aws_acm_certificate.this.arn
  validation_record_fqdns = [for record in aws_route53_record.certificate_validation : record.fqdn]
}
