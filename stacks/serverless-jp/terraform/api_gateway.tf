# 画面と API の共通の入口(ADR-0006、ADR-0009)。
#   GET /、GET /{proxy+}  静的配信の Lambda。認証なし
#   ANY /api/{proxy+}     API の Lambda。Cognito の ID トークンが要る
#
# 実行ログとアクセスログは出さない。パスに email が入り、データトレースには本文が出るためである。
resource "aws_api_gateway_rest_api" "this" {
  name = local.name

  # 既定のエッジ最適化は CloudFront を通るので、必ず REGIONAL にする。
  endpoint_configuration {
    types = ["REGIONAL"]
  }

  # 入口を独自ドメインの 1 つに絞る。
  disable_execute_api_endpoint = true

  # 静的配信の Lambda が base64 で返す gzip や画像を、元のバイト列に戻して返す。
  binary_media_types = ["*/*"]
}

resource "aws_api_gateway_authorizer" "cognito" {
  name            = "cognito"
  rest_api_id     = aws_api_gateway_rest_api.this.id
  type            = "COGNITO_USER_POOLS"
  provider_arns   = [aws_cognito_user_pool.this.arn]
  identity_source = "method.request.header.Authorization"
}

resource "aws_api_gateway_resource" "static_proxy" {
  rest_api_id = aws_api_gateway_rest_api.this.id
  parent_id   = aws_api_gateway_rest_api.this.root_resource_id
  path_part   = "{proxy+}"
}

resource "aws_api_gateway_resource" "api" {
  rest_api_id = aws_api_gateway_rest_api.this.id
  parent_id   = aws_api_gateway_rest_api.this.root_resource_id
  path_part   = "api"
}

resource "aws_api_gateway_resource" "api_proxy" {
  rest_api_id = aws_api_gateway_rest_api.this.id
  parent_id   = aws_api_gateway_resource.api.id
  path_part   = "{proxy+}"
}

locals {
  routes = {
    root   = { resource_id = aws_api_gateway_rest_api.this.root_resource_id, method = "GET", function = "static" }
    static = { resource_id = aws_api_gateway_resource.static_proxy.id, method = "GET", function = "static" }
    api    = { resource_id = aws_api_gateway_resource.api_proxy.id, method = "ANY", function = "api" }
  }
}

resource "aws_api_gateway_method" "this" {
  for_each = local.routes

  rest_api_id   = aws_api_gateway_rest_api.this.id
  resource_id   = each.value.resource_id
  http_method   = each.value.method
  authorization = each.value.function == "api" ? "COGNITO_USER_POOLS" : "NONE"
  authorizer_id = each.value.function == "api" ? aws_api_gateway_authorizer.cognito.id : null
}

resource "aws_api_gateway_integration" "this" {
  for_each = local.routes

  rest_api_id             = aws_api_gateway_rest_api.this.id
  resource_id             = each.value.resource_id
  http_method             = aws_api_gateway_method.this[each.key].http_method
  type                    = "AWS_PROXY"
  integration_http_method = "POST"
  uri                     = aws_lambda_function.this[each.value.function].invoke_arn
}

resource "aws_lambda_permission" "api_gateway" {
  for_each = {
    static = "GET/*"
    api    = "*/api/*"
  }

  statement_id  = "AllowApiGateway"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.this[each.key].function_name
  principal     = "apigateway.amazonaws.com"
  source_arn    = "${aws_api_gateway_rest_api.this.execution_arn}/${local.stage_name}/${each.value}"
}

# WAF のブロックを、API が返す 403(未登録、ロール不足)と画面で見分けるためのコードを付ける。
# 設定しないと既定の 403 になり、本文だけでは理由が分からない。文言は SPA が決める。
# WAF_BLOCKED は examples/web/src/api/client.ts と合わせる。
resource "aws_api_gateway_gateway_response" "waf_blocked" {
  rest_api_id   = aws_api_gateway_rest_api.this.id
  response_type = "WAF_FILTERED"
  status_code   = "403"

  response_templates = {
    "application/json" = jsonencode({ code = "WAF_BLOCKED", message = "Blocked by AWS WAF" })
  }
}

# REST API の変更はデプロイするまで反映されない。定義が変わったら作り直す。
resource "aws_api_gateway_deployment" "this" {
  rest_api_id = aws_api_gateway_rest_api.this.id

  triggers = {
    redeployment = sha1(jsonencode([
      aws_api_gateway_rest_api.this.binary_media_types,
      aws_api_gateway_rest_api.this.disable_execute_api_endpoint,
      aws_api_gateway_authorizer.cognito,
      aws_api_gateway_method.this,
      aws_api_gateway_integration.this,
      aws_api_gateway_gateway_response.waf_blocked,
    ]))
  }

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_api_gateway_stage" "this" {
  rest_api_id   = aws_api_gateway_rest_api.this.id
  deployment_id = aws_api_gateway_deployment.this.id
  stage_name    = local.stage_name
}

# スロットリング(ADR-0008)。ステージの既定(*/*)を API の値にし、静的配信だけ個別に決める。
# ルートを足して設定を忘れても、既定の上限が効く。
resource "aws_api_gateway_method_settings" "this" {
  for_each = {
    "*/*"          = var.api_throttle_burst
    "~1/GET"       = var.static_throttle_burst
    "{proxy+}/GET" = var.static_throttle_burst
  }

  rest_api_id = aws_api_gateway_rest_api.this.id
  stage_name  = aws_api_gateway_stage.this.stage_name
  method_path = each.key

  settings {
    throttling_rate_limit  = var.throttle_rate
    throttling_burst_limit = each.value
    metrics_enabled        = false
    logging_level          = "OFF"
    data_trace_enabled     = false
  }
}

# --- 独自ドメイン(リージョナル、東京の証明書) ---

data "aws_route53_zone" "this" {
  name         = var.hosted_zone_name
  private_zone = false
}

resource "aws_acm_certificate" "this" {
  domain_name       = local.fqdn
  validation_method = "DNS"

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_route53_record" "certificate_validation" {
  for_each = {
    for o in aws_acm_certificate.this.domain_validation_options : o.domain_name => o
  }

  zone_id         = data.aws_route53_zone.this.zone_id
  name            = each.value.resource_record_name
  type            = each.value.resource_record_type
  records         = [each.value.resource_record_value]
  ttl             = 60
  allow_overwrite = true
}

resource "aws_acm_certificate_validation" "this" {
  certificate_arn         = aws_acm_certificate.this.arn
  validation_record_fqdns = [for r in aws_route53_record.certificate_validation : r.fqdn]
}

resource "aws_api_gateway_domain_name" "this" {
  domain_name              = local.fqdn
  regional_certificate_arn = aws_acm_certificate_validation.this.certificate_arn
  security_policy          = "TLS_1_2"

  endpoint_configuration {
    types           = ["REGIONAL"]
    ip_address_type = "dualstack"
  }
}

resource "aws_api_gateway_base_path_mapping" "this" {
  api_id      = aws_api_gateway_rest_api.this.id
  stage_name  = aws_api_gateway_stage.this.stage_name
  domain_name = aws_api_gateway_domain_name.this.domain_name
}

resource "aws_route53_record" "this" {
  for_each = toset(["A", "AAAA"])

  zone_id = data.aws_route53_zone.this.zone_id
  name    = local.fqdn
  type    = each.key

  alias {
    name                   = aws_api_gateway_domain_name.this.regional_domain_name
    zone_id                = aws_api_gateway_domain_name.this.regional_zone_id
    evaluate_target_health = false
  }
}
