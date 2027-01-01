# 招待メールの送信に使う Amazon SES。
# API のタスクロールで SendEmail を呼び、ドメインの所有確認と DKIM のレコードを Route 53 に置く。
# 送信先は任意の外部のメールアドレスになるため、SES のサンドボックスを解除するまでは
# 検証済みのアドレスにしか送れない(解除は AWS のコンソールから申請する)。

resource "aws_ses_domain_identity" "this" {
  domain = var.domain_name
}

# DKIM の公開鍵を DNS に置くための 3 つのトークン。
resource "aws_ses_domain_dkim" "this" {
  domain = aws_ses_domain_identity.this.domain
}

# ドメインの所有確認用の TXT レコード。
resource "aws_route53_record" "ses_verification" {
  zone_id = data.aws_route53_zone.this.zone_id
  name    = "_amazonses.${var.domain_name}"
  type    = "TXT"
  ttl     = 600
  records = [aws_ses_domain_identity.this.verification_token]
}

# DKIM 署名用の CNAME レコード 3 件。
resource "aws_route53_record" "ses_dkim" {
  count = 3

  zone_id = data.aws_route53_zone.this.zone_id
  name    = "${aws_ses_domain_dkim.this.dkim_tokens[count.index]}._domainkey.${var.domain_name}"
  type    = "CNAME"
  ttl     = 600
  records = ["${aws_ses_domain_dkim.this.dkim_tokens[count.index]}.dkim.amazonses.com"]
}
