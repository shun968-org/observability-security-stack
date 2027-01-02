output "amp_workspace_endpoint" {
  description = "AMP のエンドポイント。Grafana のデータソースに使う"
  value       = aws_prometheus_workspace.this.prometheus_endpoint
}

output "api_lambda_role_arn" {
  description = "API の Lambda の実行ロールの ARN。cmd/migrate で DSQL のロールと対応付ける"
  value       = aws_iam_role.lambda["api"].arn
}

output "cognito_client_id" {
  description = "Cognito のアプリクライアントの ID。SPA のビルドに使う(秘密ではない)"
  value       = aws_cognito_user_pool_client.spa.id
}

output "cognito_user_pool_id" {
  description = "Cognito のユーザープールの ID。SPA のビルドと利用者の作成に使う"
  value       = aws_cognito_user_pool.this.id
}

output "deny_table_name" {
  description = "動的 IP 拒否リストの DynamoDB テーブルの名前"
  value       = aws_dynamodb_table.waf_deny.name
}

output "dsql_endpoint" {
  description = "Aurora DSQL のパブリックエンドポイント(ホスト名)"
  value       = local.dsql_endpoint
}

output "frontend_bucket_name" {
  description = "SPA のビルド成果物を置く S3 バケットの名前"
  value       = aws_s3_bucket.this["frontend"].bucket
}

output "grafana_workspace_endpoint" {
  description = "AMG のワークスペースのエンドポイント。作らないときは null"
  value       = one(aws_grafana_workspace.this[*].endpoint)
}

output "guardduty_detector_id" {
  description = "GuardDuty の検知器の ID"
  value       = aws_guardduty_detector.this.id
}

output "rest_api_id" {
  description = "REST API の ID"
  value       = aws_api_gateway_rest_api.this.id
}

output "url" {
  description = "画面と API の URL"
  value       = "https://${local.fqdn}"
}

output "waf_log_group_name" {
  description = "WAF のログのロググループの名前"
  value       = aws_cloudwatch_log_group.waf.name
}

output "web_acl_arn" {
  description = "WAF の Web ACL の ARN"
  value       = aws_wafv2_web_acl.this.arn
}
