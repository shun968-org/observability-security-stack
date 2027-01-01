# API の Lambda 関数。Go のバイナリを provided.al2023 の arm64 で動かす(ADR-0001、ADR-0004)。
# パッケージは S3 に置いた zip を読む。VPC には入れず、DSQL のパブリックエンドポイントへ出る。
resource "aws_lambda_function" "api" {
  function_name = "${local.name}-api"
  role          = aws_iam_role.lambda.arn
  runtime       = "provided.al2023"
  handler       = "bootstrap"
  architectures = ["arm64"]
  memory_size   = var.lambda_memory_mb
  timeout       = var.lambda_timeout_seconds

  # 予約同時実行数。大量アクセス時に同時に動く実行環境の数を抑え、
  # DSQL への接続数と Lambda の費用の上限を作る(ADR-0007)。追加料金はかからない。
  reserved_concurrent_executions = var.lambda_reserved_concurrency

  s3_bucket        = aws_s3_bucket.artifacts.id
  s3_key           = aws_s3_object.lambda_package.key
  source_code_hash = filebase64sha256(var.lambda_zip_path)

  # ADOT の Lambda レイヤー(Collector の拡張機能)。X-Ray と AMP への送信を担う。
  layers = [var.adot_collector_layer_arn]

  # X-Ray のアクティブトレース。Lambda のサービスセグメントも X-Ray に出る。
  tracing_config {
    mode = "Active"
  }

  environment {
    variables = {
      # Aurora DSQL のパブリックエンドポイントと接続の設定(ADR-0001)。
      DSQL_ENDPOINT  = local.dsql_endpoint
      DSQL_REGION    = data.aws_region.current.region
      DSQL_MAX_CONNS = tostring(var.dsql_max_conns)
      # 最初の admin の email と、検証用の既定のユーザ(email を渡すヘッダがないとき)。
      INITIAL_ADMIN_EMAIL = var.initial_admin_email
      AUTH_DEFAULT_EMAIL  = var.initial_admin_email
      # ADOT の Lambda レイヤーが読む Collector の設定(ADR-0003)。
      OPENTELEMETRY_COLLECTOR_CONFIG_URI = local.collector_config_uri
      OTEL_SERVICE_NAME                  = "orders-api"
    }
  }

  depends_on = [
    aws_cloudwatch_log_group.lambda_api,
    aws_iam_role_policy.lambda_artifacts,
    aws_s3_object.collector_config,
    aws_s3_object.lambda_package,
  ]

  tags = {
    Name = "${local.name}-api"
  }
}

# Function URL。IAM 認証(AWS_IAM)にして、CloudFront の OAC からだけ呼べるようにする。
# CloudFront は OAC で署名するので、Function URL を直接呼ぶと 403 になる(ADR-0002)。
resource "aws_lambda_function_url" "api" {
  function_name      = aws_lambda_function.api.function_name
  authorization_type = "AWS_IAM"
  invoke_mode        = "BUFFERED"
}

# Lambda のログを置くロググループ。保持期間を 7 日に明示する(ADR-0008)。
# アプリは SQL と結果をログに出さず、リクエストごとの info ログも出さない(ADR-0001、ADR-0008)。
resource "aws_cloudwatch_log_group" "lambda_api" {
  name              = "/aws/lambda/${local.name}-api"
  retention_in_days = 7

  tags = {
    Name = "${local.name}-api"
  }
}
