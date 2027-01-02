# アプリのメトリクスの保存先(AMP)。API の Lambda の ADOT レイヤーが SigV4 の署名付きで送る(ADR-0004)。
# トレースの保存先の X-Ray には、作るリソースがない。
resource "aws_prometheus_workspace" "this" {
  alias = local.name
}

# --- 画面(AMG) ---
# X-Ray、AMP、CloudWatch を 1 つの画面で見る。ログインには IAM Identity Center が要る。
# 用意できないとき、費用を抑えたいときは enable_grafana = false で作らない。

data "aws_iam_policy_document" "grafana_assume_role" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["grafana.amazonaws.com"]
    }

    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account_id]
    }
  }
}

resource "aws_iam_role" "grafana" {
  count = var.enable_grafana ? 1 : 0

  name_prefix        = "${local.name}-grafana-"
  assume_role_policy = data.aws_iam_policy_document.grafana_assume_role.json
}

resource "aws_iam_role_policy_attachment" "grafana" {
  for_each = var.enable_grafana ? toset([
    "AmazonPrometheusQueryAccess",
    "AWSXrayReadOnlyAccess",
    "CloudWatchReadOnlyAccess",
  ]) : toset([])

  role       = aws_iam_role.grafana[0].name
  policy_arn = "arn:aws:iam::aws:policy/${each.key}"
}

resource "aws_grafana_workspace" "this" {
  count = var.enable_grafana ? 1 : 0

  name                     = local.name
  account_access_type      = "CURRENT_ACCOUNT"
  authentication_providers = ["AWS_SSO"]
  permission_type          = "SERVICE_MANAGED"
  role_arn                 = aws_iam_role.grafana[0].arn
  data_sources             = ["CLOUDWATCH", "PROMETHEUS", "XRAY"]

  # X-Ray のデータソースはプラグインで、最初は入っていない。
  # 管理者が Grafana の画面からプラグインを入れられるようにする。
  configuration = jsonencode({
    plugins         = { pluginAdminEnabled = true }
    unifiedAlerting = { enabled = false }
  })
}
