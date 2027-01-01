# Amazon Managed Service for Prometheus(AMP)のワークスペース。
# アプリのメトリクスを保存し、PromQL で集計する。ADOT の Lambda レイヤーの Collector は
# このワークスペースの remote write エンドポイントへ送る(locals.tf の collector_config を参照)。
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

  tags = {
    Name = local.name
  }
}

# X-Ray はトレースを受け取るだけで、作るリソースはない。
# ADOT の Lambda レイヤーの awsxray エクスポーターが、パブリックエンドポイント経由で送る。
