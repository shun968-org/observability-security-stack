locals {
  # リソース名の接頭辞。ALB などの名前は 32 文字までと短いため短くしている。
  name = "obs-sec-stack"

  # ALB の OIDC 認証(Google)に使うクライアント ID とシークレットを入れる
  # Secrets Manager のシークレット名。シークレットは手作業で作る。
  google_oauth_secret_name = "${local.name}/google-oauth"

  # AZ 名をキー、連番を値にした map。サブネットの for_each に使う。
  az_names = slice(data.aws_availability_zones.available.names, 0, 2)
  azs      = { for index, name in local.az_names : name => index }

  # 踏み台まわりのリソースを作る数。count に渡して 0 個か 1 個かを切り替える。
  bastion_count = var.bastion_enabled ? 1 : 0

  # 置くインターフェース型 VPC エンドポイントのサービス名の末尾。
  # 2 つの AZ に 1 つずつ置く。
  # SSM の 3 種は踏み台への接続にだけ使うので、踏み台と同じ変数で作る・消すを切り替える。
  interface_endpoints = setunion(
    [
      "xray",
      "aps-workspaces",
      "logs",
      "ecr.api",
      "ecr.dkr",
      "secretsmanager",
      "email",
    ],
    var.bastion_enabled ? ["ssm", "ssmmessages", "ec2messages"] : [],
  )

  # AMP の remote write のエンドポイント。ワークスペースの ID から組み立てる。
  remote_write_endpoint = "https://aps-workspaces.${data.aws_region.current.region}.amazonaws.com/workspaces/${aws_prometheus_workspace.this.id}/api/v1/remote_write"

  # API のイメージ。ECR はタグを上書きできないので、push のたびに新しいタグにする。
  api_image = coalesce(
    var.api_image,
    "${aws_ecr_repository.api.repository_url}:${var.api_image_tag}",
  )

  # Web のイメージ。ECR はタグを上書きできないので、push のたびに新しいタグにする。
  web_image = coalesce(
    var.web_image,
    "${aws_ecr_repository.web.repository_url}:${var.web_image_tag}",
  )

  # ALB の OIDC 認証(Google)の設定。
  oidc_authenticate = {
    authorization_endpoint     = "https://accounts.google.com/o/oauth2/v2/auth"
    client_id                  = local.google_oauth.client_id
    client_secret              = local.google_oauth.client_secret
    issuer                     = "https://accounts.google.com"
    token_endpoint             = "https://oauth2.googleapis.com/token"
    user_info_endpoint         = "https://openidconnect.googleapis.com/v1/userinfo"
    scope                      = "openid email profile"
    session_cookie_name        = "AWSELB_obs_sec_stack"
    session_timeout            = 3600
    on_unauthenticated_request = "authenticate"
  }

  # ADOT Collector のイメージは public.ecr.aws にあり、NAT Gateway がないため
  # タスクから直接は取れない。プルスルーキャッシュで自分の ECR に取り込んだ先から取る。
  # タグはバージョンで固定する(latest は使わない)。
  collector_image = coalesce(
    var.collector_image,
    "${data.aws_caller_identity.current.account_id}.dkr.ecr.${data.aws_region.current.region}.amazonaws.com/ecr-public/aws-observability/aws-otel-collector:${var.collector_image_tag}",
  )

  # ADOT Collector の設定。環境変数 AOT_CONFIG_CONTENT でサイドカーに渡す。
  # 受け口は localhost だけに開き、トレースは X-Ray、メトリクスは AMP へ送る。
  collector_config = <<-YAML
    receivers:
      otlp:
        protocols:
          grpc:
            endpoint: 127.0.0.1:4317
          http:
            endpoint: 127.0.0.1:4318
    processors:
      batch:
    exporters:
      awsxray:
        region: ${data.aws_region.current.region}
      prometheusremotewrite:
        endpoint: ${local.remote_write_endpoint}
        auth:
          authenticator: sigv4auth
    extensions:
      sigv4auth:
        region: ${data.aws_region.current.region}
        service: aps
    service:
      extensions: [sigv4auth]
      pipelines:
        traces:
          receivers: [otlp]
          processors: [batch]
          exporters: [awsxray]
        metrics:
          receivers: [otlp]
          processors: [batch]
          exporters: [prometheusremotewrite]
  YAML
}
