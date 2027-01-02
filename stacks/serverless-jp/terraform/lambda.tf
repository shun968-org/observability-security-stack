# Lambda 関数 4 つ。パッケージは scripts/build-lambda.sh で作る。
# どれも VPC の外で動かし、東京のエンドポイントにだけ接続する(ADR-0001)。
locals {
  # -1 は予約なし。
  user_facing_concurrency = var.enable_lambda_reserved_concurrency ? var.lambda_reserved_concurrency : -1

  functions = {
    api = {
      memory_mb   = var.api_memory_mb
      timeout     = var.api_timeout_seconds
      concurrency = local.user_facing_concurrency
      # ADOT の Lambda レイヤー(Collector の拡張機能)。X-Ray と AMP への送信を担う。
      layers = [var.adot_collector_layer_arn]
      environment = {
        DSQL_ENDPOINT  = local.dsql_endpoint
        DSQL_REGION    = data.aws_region.current.region
        DSQL_USER      = "orders_api"
        DSQL_MAX_CONNS = tostring(var.dsql_max_conns)

        OPENTELEMETRY_COLLECTOR_CONFIG_URI = "s3://${local.artifacts_bucket_name}.s3.${data.aws_region.current.region}.amazonaws.com/${aws_s3_object.collector_config.key}"
        OTEL_SERVICE_NAME                  = "orders-api"
        # SDK の既定は TLS だが、同じ実行環境の Collector は平文で待ち受けるので http を指定する。
        OTEL_EXPORTER_OTLP_ENDPOINT = "http://127.0.0.1:4317"
      }
    }
    static = {
      memory_mb   = 256
      timeout     = 10
      concurrency = local.user_facing_concurrency
      layers      = []
      environment = { FRONTEND_BUCKET = aws_s3_bucket.this["frontend"].id }
    }
    # 次の 2 つは利用者のリクエストでは動かないので、同時実行を予約しない。
    record-blocked = {
      memory_mb   = 128
      timeout     = 30
      concurrency = -1
      layers      = []
      environment = {
        DENY_TABLE   = aws_dynamodb_table.waf_deny.name
        DENY_RULE_ID = local.deny_rule_name
      }
    }
    sync-ipset = {
      memory_mb   = 128
      timeout     = 30
      concurrency = -1
      layers      = []
      environment = {
        DENY_TABLE         = aws_dynamodb_table.waf_deny.name
        DENY_IPV4_SET_ID   = aws_wafv2_ip_set.deny["IPV4"].id
        DENY_IPV4_SET_NAME = aws_wafv2_ip_set.deny["IPV4"].name
        DENY_IPV6_SET_ID   = aws_wafv2_ip_set.deny["IPV6"].id
        DENY_IPV6_SET_NAME = aws_wafv2_ip_set.deny["IPV6"].name
      }
    }
  }
}

resource "aws_lambda_function" "this" {
  for_each = local.functions

  function_name = local.function_names[each.key]
  role          = aws_iam_role.lambda[each.key].arn
  runtime       = "provided.al2023"
  handler       = "bootstrap"
  architectures = ["arm64"]
  memory_size   = each.value.memory_mb
  timeout       = each.value.timeout
  layers        = each.value.layers

  # 同時に動く実行環境の数を抑え、費用と DSQL への接続数の上限を作る(ADR-0008)。
  reserved_concurrent_executions = each.value.concurrency

  filename         = "${var.lambda_dist_dir}/${each.key}.zip"
  source_code_hash = filebase64sha256("${var.lambda_dist_dir}/${each.key}.zip")

  tracing_config {
    mode = each.key == "api" ? "Active" : "PassThrough"
  }

  environment {
    variables = each.value.environment
  }

  depends_on = [
    aws_cloudwatch_log_group.lambda,
    aws_iam_role_policy.lambda_logs,
    aws_iam_role_policy.lambda,
  ]
}

# ログは 7 日で消す。アプリは SQL、結果、email をログに出さない。
resource "aws_cloudwatch_log_group" "lambda" {
  for_each = local.function_names

  name              = "/aws/lambda/${each.value}"
  retention_in_days = 7
}
