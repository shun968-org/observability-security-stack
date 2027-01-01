# S3 のフロントエンド用の OAC(Origin Access Control)。CloudFront が S3 に署名して読む。
resource "aws_cloudfront_origin_access_control" "frontend" {
  name                              = "${local.name}-frontend"
  origin_access_control_origin_type = "s3"
  signing_behavior                  = "always"
  signing_protocol                  = "sigv4"
}

# Lambda の Function URL 用の OAC。CloudFront が SigV4 で署名して呼ぶ(ADR-0002)。
resource "aws_cloudfront_origin_access_control" "api" {
  name                              = "${local.name}-api"
  origin_access_control_origin_type = "lambda"
  signing_behavior                  = "always"
  signing_protocol                  = "sigv4"
}

# セキュリティヘッダーを付けるレスポンスヘッダーポリシー。
resource "aws_cloudfront_response_headers_policy" "security" {
  name = "${local.name}-security-headers"

  security_headers_config {
    content_type_options {
      override = true
    }
    frame_options {
      frame_option = "DENY"
      override     = true
    }
    referrer_policy {
      referrer_policy = "strict-origin-when-cross-origin"
      override        = true
    }
    strict_transport_security {
      access_control_max_age_sec = 31536000
      include_subdomains         = true
      preload                    = false
      override                   = true
    }
  }
}

# 1 つのディストリビューションで、`/` は S3、`/api/*` は Lambda の Function URL に振り分ける。
# フロントエンドと API が同じホスト名になるので、CORS は要らない(ADR-0002)。
# CloudFront の定額プラン(Pro)は費用の上限を作るために使う(ADR-0007)。
# provider v6.75.0 の aws_cloudfront_distribution にプランを選ぶ引数はないため、
# Terraform では設定しない。apply のあとにコンソールで選ぶ(terraform/README.md)。
resource "aws_cloudfront_distribution" "this" {
  enabled             = true
  is_ipv6_enabled     = true
  comment             = "${local.name} frontend and API"
  default_root_object = "index.html"
  aliases             = [var.domain_name]

  # 北米・欧州・アジアのエッジを使う(費用を抑えるため、全エッジは使わない)。
  price_class = "PriceClass_200"

  origin {
    origin_id                = "s3-frontend"
    domain_name              = aws_s3_bucket.frontend.bucket_regional_domain_name
    origin_access_control_id = aws_cloudfront_origin_access_control.frontend.id
  }

  origin {
    origin_id                = "lambda-api"
    domain_name              = local.function_url_host
    origin_access_control_id = aws_cloudfront_origin_access_control.api.id

    custom_origin_config {
      http_port              = 80
      https_port             = 443
      origin_protocol_policy = "https-only"
      origin_ssl_protocols   = ["TLSv1.2"]
      origin_read_timeout    = 30
    }
  }

  # `/` は S3 の静的ファイル。
  default_cache_behavior {
    target_origin_id       = "s3-frontend"
    viewer_protocol_policy = "redirect-to-https"
    allowed_methods        = ["GET", "HEAD", "OPTIONS"]
    cached_methods         = ["GET", "HEAD"]
    compress               = true

    cache_policy_id            = data.aws_cloudfront_cache_policy.caching_optimized.id
    response_headers_policy_id = aws_cloudfront_response_headers_policy.security.id
  }

  # `/api/*` は Lambda の Function URL。キャッシュしない。
  # Function URL は IAM 認証で、CloudFront の OAC が署名する。
  ordered_cache_behavior {
    path_pattern           = "/api/*"
    target_origin_id       = "lambda-api"
    viewer_protocol_policy = "https-only"
    allowed_methods        = ["DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT"]
    cached_methods         = ["GET", "HEAD"]
    compress               = true

    cache_policy_id            = data.aws_cloudfront_cache_policy.caching_disabled.id
    origin_request_policy_id   = data.aws_cloudfront_origin_request_policy.all_viewer_except_host_header.id
    response_headers_policy_id = aws_cloudfront_response_headers_policy.security.id
  }

  restrictions {
    geo_restriction {
      restriction_type = "none"
    }
  }

  viewer_certificate {
    acm_certificate_arn      = aws_acm_certificate.this.arn
    ssl_support_method       = "sni-only"
    minimum_protocol_version = "TLSv1.2_2021"
  }

  # WAF は CloudFront に付ける(us-east-1 の Web ACL)。
  web_acl_id = aws_wafv2_web_acl.this.arn

  tags = {
    Name = local.name
  }
}

# CloudFront が Lambda の Function URL を IAM 認証で呼ぶ許可。
# 発行元をこのディストリビューションに絞る。
resource "aws_lambda_permission" "function_url_cloudfront" {
  statement_id           = "AllowCloudFrontInvokeFunctionUrl"
  action                 = "lambda:InvokeFunctionUrl"
  function_name          = aws_lambda_function.api.function_name
  principal              = "cloudfront.amazonaws.com"
  source_arn             = aws_cloudfront_distribution.this.arn
  function_url_auth_type = "AWS_IAM"
}

# OAC は Function URL の呼び出しに加えて、関数の呼び出しの許可も使う。
resource "aws_lambda_permission" "function_cloudfront" {
  statement_id  = "AllowCloudFrontInvokeFunction"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.api.function_name
  principal     = "cloudfront.amazonaws.com"
  source_arn    = aws_cloudfront_distribution.this.arn
}
