# --- Lambda の実行ロール ---
# アプリと ADOT の Lambda レイヤー(Collector)が使う。

data "aws_iam_policy_document" "lambda_assume_role" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["lambda.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "lambda" {
  name_prefix        = "${local.name}-lambda-"
  assume_role_policy = data.aws_iam_policy_document.lambda_assume_role.json
}

# CloudWatch Logs への書き込み。
data "aws_iam_policy_document" "lambda_logs" {
  statement {
    actions = [
      "logs:CreateLogStream",
      "logs:PutLogEvents",
    ]
    resources = ["${aws_cloudwatch_log_group.lambda_api.arn}:*"]
  }
}

resource "aws_iam_role_policy" "lambda_logs" {
  name   = "cloudwatch-logs"
  role   = aws_iam_role.lambda.id
  policy = data.aws_iam_policy_document.lambda_logs.json
}

# Aurora DSQL への接続。トークンの生成は手元の署名なので、DbConnect の権限だけを付ける。
# 接続するユーザが admin のときは DbConnectAdmin を使うため、両方を付ける(ADR-0001)。
data "aws_iam_policy_document" "lambda_dsql" {
  statement {
    actions = [
      "dsql:DbConnect",
      "dsql:DbConnectAdmin",
    ]
    resources = [aws_dsql_cluster.this.arn]
  }
}

resource "aws_iam_role_policy" "lambda_dsql" {
  name   = "dsql-connect"
  role   = aws_iam_role.lambda.id
  policy = data.aws_iam_policy_document.lambda_dsql.json
}

# Lambda のパッケージと Collector の設定を S3 から読む。
data "aws_iam_policy_document" "lambda_artifacts" {
  statement {
    actions = ["s3:GetObject"]
    resources = [
      "${aws_s3_bucket.artifacts.arn}/${aws_s3_object.lambda_package.key}",
      "${aws_s3_bucket.artifacts.arn}/${aws_s3_object.collector_config.key}",
    ]
  }
}

resource "aws_iam_role_policy" "lambda_artifacts" {
  name   = "read-artifacts"
  role   = aws_iam_role.lambda.id
  policy = data.aws_iam_policy_document.lambda_artifacts.json
}

# AMP への書き込み(aps:RemoteWrite)。Collector の SigV4 の署名に使う。
resource "aws_iam_role_policy_attachment" "lambda_amp" {
  role       = aws_iam_role.lambda.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonPrometheusRemoteWriteAccess"
}

# X-Ray への送信。Collector の awsxray エクスポーターが使う。
resource "aws_iam_role_policy_attachment" "lambda_xray" {
  role       = aws_iam_role.lambda.name
  policy_arn = "arn:aws:iam::aws:policy/AWSXRayDaemonWriteAccess"
}

# --- AMG(Managed Grafana)のロール ---
# Grafana が X-Ray、AMP、CloudWatch を読むために引き受ける。

data "aws_iam_policy_document" "grafana_assume_role" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["grafana.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "grafana" {
  name_prefix        = "${local.name}-grafana-"
  assume_role_policy = data.aws_iam_policy_document.grafana_assume_role.json
}

resource "aws_iam_role_policy_attachment" "grafana_cloudwatch" {
  role       = aws_iam_role.grafana.name
  policy_arn = "arn:aws:iam::aws:policy/CloudWatchReadOnlyAccess"
}

resource "aws_iam_role_policy_attachment" "grafana_xray" {
  role       = aws_iam_role.grafana.name
  policy_arn = "arn:aws:iam::aws:policy/AWSXrayReadOnlyAccess"
}

resource "aws_iam_role_policy_attachment" "grafana_amp" {
  role       = aws_iam_role.grafana.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonPrometheusQueryAccess"
}
