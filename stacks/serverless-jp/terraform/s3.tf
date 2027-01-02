# S3 バケット 2 つ。どちらも非公開で、Lambda の実行ロールからだけ読む(ADR-0006)。
# 中身は作り直せるので、terraform destroy でバケットごと消せるようにする。
#   frontend:  SPA のビルド成果物。scripts/deploy-web.sh が置く
#   artifacts: ADOT レイヤーの Collector の設定
resource "aws_s3_bucket" "this" {
  for_each = {
    frontend  = local.frontend_bucket_name
    artifacts = local.artifacts_bucket_name
  }

  bucket        = each.value
  force_destroy = true
}

resource "aws_s3_bucket_public_access_block" "this" {
  for_each = aws_s3_bucket.this

  bucket                  = each.value.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_server_side_encryption_configuration" "this" {
  for_each = aws_s3_bucket.this

  bucket = each.value.id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

# ADOT の Lambda レイヤーが起動時に読む Collector の設定(ADR-0004)。
resource "aws_s3_object" "collector_config" {
  bucket       = aws_s3_bucket.this["artifacts"].id
  key          = "collector.yaml"
  content_type = "application/yaml"
  content = templatefile("${path.module}/../examples/otel-go/collector-lambda.yaml", {
    region                = data.aws_region.current.region
    remote_write_endpoint = "${aws_prometheus_workspace.this.prometheus_endpoint}api/v1/remote_write"
  })
}
