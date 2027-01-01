locals {
  # リソース名の接頭辞。短くしている。
  name = "obs-sec-sl"

  # フロントエンドの S3 バケット名。世界で一意にする必要があるため、アカウント ID を入れる。
  frontend_bucket_name = "${local.name}-frontend-${data.aws_caller_identity.current.account_id}"

  # Lambda のパッケージと Collector の設定を置く S3 バケット名。
  artifacts_bucket_name = "${local.name}-artifacts-${data.aws_caller_identity.current.account_id}"

  # Aurora DSQL のパブリックエンドポイント。クラスタ ID とリージョンから組み立てる。
  dsql_endpoint = "${aws_dsql_cluster.this.identifier}.dsql.${data.aws_region.current.region}.on.aws"

  # Function URL のホスト名(スキームと末尾の / を除いたもの)。CloudFront のオリジンに使う。
  function_url_host = replace(replace(aws_lambda_function_url.api.function_url, "https://", ""), "/", "")

  # AMP の remote write のエンドポイント。ワークスペースの ID から組み立てる。
  remote_write_endpoint = "https://aps-workspaces.${data.aws_region.current.region}.amazonaws.com/workspaces/${aws_prometheus_workspace.this.id}/api/v1/remote_write"

  # Collector の設定の置き場所。ADOT の Lambda レイヤーが起動時に S3 から読む。
  collector_config_uri = "s3://${local.artifacts_bucket_name}.s3.${data.aws_region.current.region}.amazonaws.com/collector.yaml"

  # ADOT の Lambda レイヤーが読む Collector の設定(ADR-0003)。
  # アプリからは OTLP(localhost:4317)で受け取り、トレースは X-Ray、メトリクスは
  # SigV4 の署名付きで AMP へ送る。ログは Lambda の標準出力から CloudWatch Logs へ届く。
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
