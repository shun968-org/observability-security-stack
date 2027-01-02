# Amazon Managed Service for Prometheus(AMP)のワークスペース。
# アプリのメトリクスを保存し、PromQL で集計する。Collector はこのワークスペースの
# remote write エンドポイントへ送る(locals.tf の collector_config を参照)。
resource "aws_prometheus_workspace" "this" {
  alias = local.name

  tags = {
    Name = local.name
  }
}

# Amazon Managed Grafana(AMG)のワークスペース。
# データを持たず、X-Ray、AMP、CloudWatch をつないで 1 つの画面で見せる。
# ログインは IAM Identity Center(AWS_SSO)を使う。
resource "aws_grafana_workspace" "this" {
  name                     = local.name
  account_access_type      = "CURRENT_ACCOUNT"
  authentication_providers = ["AWS_SSO"]
  permission_type          = "SERVICE_MANAGED"
  role_arn                 = aws_iam_role.grafana.arn

  # X-Ray のデータソースはプラグインで、最初は入っていない。
  # 管理者が Grafana の画面や API からプラグインを入れられるようにする。
  configuration = jsonencode({
    plugins         = { pluginAdminEnabled = true }
    unifiedAlerting = { enabled = false }
  })

  tags = {
    Name = local.name
  }
}

# X-Ray はトレースを受け取るだけで、作るリソースはない。
# Collector の awsxray エクスポーターが、VPC エンドポイント(xray)を通して送る。
