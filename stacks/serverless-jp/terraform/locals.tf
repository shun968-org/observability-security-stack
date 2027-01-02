locals {
  # リソース名の接頭辞。ecs 構成や serverless 構成と重ならない。
  name = "obs-sec-jp"

  tags = {
    Project  = "observability-security-stack-serverless-jp"
    Exercise = "terraform"
  }

  account_id = data.aws_caller_identity.current.account_id

  # 画面と API のホスト名。
  fqdn = "${var.subdomain}.${var.hosted_zone_name}"

  stage_name = "prod"

  # 拒否リストの WAF ルールの名前。record-blocked が、このルール自身のブロックを数えないために使う。
  deny_rule_name = "DenyIpSet"

  function_names = {
    for f in ["api", "static", "record-blocked", "sync-ipset"] : f => "${local.name}-${f}"
  }

  frontend_bucket_name  = "${local.name}-frontend-${local.account_id}"
  artifacts_bucket_name = "${local.name}-artifacts-${local.account_id}"

  # Aurora DSQL のパブリックエンドポイント。
  dsql_endpoint = "${aws_dsql_cluster.this.identifier}.dsql.${data.aws_region.current.region}.on.aws"
}
