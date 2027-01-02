# --- Lambda の実行ロール(関数ごとに分け、要る操作だけを許可する) ---

data "aws_iam_policy_document" "lambda_assume_role" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["lambda.amazonaws.com"]
    }
  }
}

# 名前を固定する。DSQL のロールとこのロールの ARN を cmd/migrate で対応付けるためである。
resource "aws_iam_role" "lambda" {
  for_each = local.function_names

  name               = "${each.value}-lambda"
  assume_role_policy = data.aws_iam_policy_document.lambda_assume_role.json
}

data "aws_iam_policy_document" "lambda_logs" {
  for_each = aws_cloudwatch_log_group.lambda

  statement {
    actions   = ["logs:CreateLogStream", "logs:PutLogEvents"]
    resources = ["${each.value.arn}:*"]
  }
}

resource "aws_iam_role_policy" "lambda_logs" {
  for_each = aws_iam_role.lambda

  name   = "cloudwatch-logs"
  role   = each.value.id
  policy = data.aws_iam_policy_document.lambda_logs[each.key].json
}

data "aws_iam_policy_document" "api" {
  # 専用の DB ロール(orders_api)でだけ接続する。admin で接続する DbConnectAdmin は付けない。
  statement {
    sid       = "ConnectToDsql"
    actions   = ["dsql:DbConnect"]
    resources = [aws_dsql_cluster.this.arn]
  }

  statement {
    sid       = "ReadCollectorConfig"
    actions   = ["s3:GetObject"]
    resources = ["${aws_s3_bucket.this["artifacts"].arn}/collector.yaml"]
  }

  statement {
    sid       = "WriteMetrics"
    actions   = ["aps:RemoteWrite"]
    resources = [aws_prometheus_workspace.this.arn]
  }

  # X-Ray の書き込みはリソースを絞れない。
  statement {
    sid = "WriteTraces"
    actions = [
      "xray:GetSamplingRules",
      "xray:GetSamplingStatisticSummaries",
      "xray:GetSamplingTargets",
      "xray:PutTelemetryRecords",
      "xray:PutTraceSegments",
    ]
    resources = ["*"]
  }
}

data "aws_iam_policy_document" "static" {
  statement {
    sid       = "ReadFrontend"
    actions   = ["s3:GetObject"]
    resources = ["${aws_s3_bucket.this["frontend"].arn}/*"]
  }

  # これがないと、S3 はファイルがないときに 404 ではなく 403 を返す。
  statement {
    sid       = "DistinguishMissingFiles"
    actions   = ["s3:ListBucket"]
    resources = [aws_s3_bucket.this["frontend"].arn]
  }
}

data "aws_iam_policy_document" "record_blocked" {
  statement {
    actions   = ["dynamodb:GetItem", "dynamodb:PutItem"]
    resources = [aws_dynamodb_table.waf_deny.arn]
  }
}

data "aws_iam_policy_document" "sync_ipset" {
  statement {
    actions   = ["dynamodb:Scan"]
    resources = [aws_dynamodb_table.waf_deny.arn]
  }

  statement {
    actions   = ["wafv2:GetIPSet", "wafv2:UpdateIPSet"]
    resources = [for s in aws_wafv2_ip_set.deny : s.arn]
  }
}

resource "aws_iam_role_policy" "lambda" {
  for_each = {
    api            = data.aws_iam_policy_document.api.json
    static         = data.aws_iam_policy_document.static.json
    record-blocked = data.aws_iam_policy_document.record_blocked.json
    sync-ipset     = data.aws_iam_policy_document.sync_ipset.json
  }

  name   = "app"
  role   = aws_iam_role.lambda[each.key].id
  policy = each.value
}
