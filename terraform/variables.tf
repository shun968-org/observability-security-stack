variable "adot_collector_layer_arn" {
  description = "ADOT の Lambda レイヤー(Collector の拡張機能、arm64)の ARN。東京リージョンの公式のレイヤーを指定する"
  type        = string
  default     = "arn:aws:lambda:ap-northeast-1:901920570463:layer:aws-otel-collector-arm64-ver-1-166-0:1"
}

variable "cloudfront_4xx_error_rate_threshold" {
  description = "CloudFront の 4xx エラー率(5 分間の平均、%)がこの値を超えたらアラームにする"
  type        = number
  default     = 10

  validation {
    condition     = var.cloudfront_4xx_error_rate_threshold > 0 && var.cloudfront_4xx_error_rate_threshold <= 100
    error_message = "cloudfront_4xx_error_rate_threshold には 0 より大きく 100 以下の値を指定する。"
  }
}

variable "cloudfront_5xx_error_rate_threshold" {
  description = "CloudFront の 5xx エラー率(5 分間の平均、%)がこの値を超えたらアラームにする"
  type        = number
  default     = 5

  validation {
    condition     = var.cloudfront_5xx_error_rate_threshold > 0 && var.cloudfront_5xx_error_rate_threshold <= 100
    error_message = "cloudfront_5xx_error_rate_threshold には 0 より大きく 100 以下の値を指定する。"
  }
}

variable "cloudfront_requests_alarm_threshold" {
  description = "CloudFront のリクエスト数(5 分間の合計)がこの値を超えたらアラームにする。通常時は月 100 万で 5 分あたり約 1,700"
  type        = number
  default     = 100000

  validation {
    condition     = var.cloudfront_requests_alarm_threshold > 0
    error_message = "cloudfront_requests_alarm_threshold には 0 より大きい値を指定する。"
  }
}

variable "domain_name" {
  description = "CloudFront に付けるドメイン名。Route 53 で登録したドメインで、同じ名前のパブリックホストゾーンがあること"
  type        = string
}

variable "dsql_dpu_alarm_threshold" {
  description = "Aurora DSQL の TotalDPU(5 分間の合計)がこの値を超えたらアラームにする。検証の規模に合わせて決める"
  type        = number
  default     = 100000

  validation {
    condition     = var.dsql_dpu_alarm_threshold > 0
    error_message = "dsql_dpu_alarm_threshold には 0 より大きい値を指定する。"
  }
}

variable "dsql_max_conns" {
  description = "Lambda の実行環境ごとの DSQL の最大接続数。1〜3 の範囲(ADR-0001)"
  type        = number
  default     = 2

  validation {
    condition     = var.dsql_max_conns >= 1 && var.dsql_max_conns <= 3
    error_message = "dsql_max_conns には 1 から 3 の値を指定する。"
  }
}

variable "initial_admin_email" {
  description = "最初の admin ユーザの email。users テーブルが空のときだけ使う。検証用の既定のユーザ(email を渡すヘッダがないとき)にも使う"
  type        = string
  default     = "admin@example.com"
}

variable "lambda_memory_mb" {
  description = "API の Lambda のメモリ(MB)。CPU はメモリに比例する"
  type        = number
  default     = 512

  validation {
    condition     = var.lambda_memory_mb >= 128 && var.lambda_memory_mb <= 10240
    error_message = "lambda_memory_mb には 128 から 10240 の値を指定する。"
  }
}

variable "lambda_reserved_concurrency" {
  description = "API の Lambda の予約同時実行数。同時に動く実行環境の上限(ADR-0007)。DSQL の最大接続数(dsql_max_conns)を掛けた数が接続数の上限になる"
  type        = number
  default     = 5

  validation {
    condition     = var.lambda_reserved_concurrency >= 1 && var.lambda_reserved_concurrency <= 100
    error_message = "lambda_reserved_concurrency には 1 から 100 の値を指定する。"
  }
}

variable "lambda_timeout_seconds" {
  description = "API の Lambda のタイムアウト(秒)。CloudFront のオリジンのタイムアウト(30 秒)に合わせる"
  type        = number
  default     = 30

  validation {
    condition     = var.lambda_timeout_seconds >= 1 && var.lambda_timeout_seconds <= 30
    error_message = "lambda_timeout_seconds には 1 から 30 の値を指定する。"
  }
}

variable "lambda_zip_path" {
  description = "API の Lambda のパッケージ(zip)のパス。scripts/build-lambda.sh で作る"
  type        = string
  default     = "../examples/otel-go/dist/orders-api.zip"
}

variable "monthly_budget_usd" {
  description = "AWS Budgets の月額の予算(USD)。実績が 80% と 100%、予測が 100% を超えたら SNS で通知する"
  type        = number
  default     = 50

  validation {
    condition     = var.monthly_budget_usd > 0
    error_message = "monthly_budget_usd には 0 より大きい値を指定する。"
  }
}

variable "slack_channel_id" {
  description = "通知先の Slack チャンネル ID(例: C07EZ1ABC23)"
  type        = string
}

variable "slack_team_id" {
  description = "認可済みの Slack ワークスペース ID(例: T07EA123LEP)"
  type        = string
}

variable "waf_blocked_requests_alarm_threshold" {
  description = "AWS WAF がブロックしたリクエスト数(5 分間の合計)がこの値を超えたらアラームにする"
  type        = number
  default     = 1000

  validation {
    condition     = var.waf_blocked_requests_alarm_threshold > 0
    error_message = "waf_blocked_requests_alarm_threshold には 0 より大きい値を指定する。"
  }
}

variable "waf_rate_limit" {
  description = "WAF のレートベースルールの上限。1 つの送信元 IP から評価ウィンドウ内にこの回数を超えたらブロックする。最小値は 10"
  type        = number
  default     = 200

  validation {
    condition     = var.waf_rate_limit >= 10
    error_message = "waf_rate_limit には 10 以上の値を指定する(WAF の最小値)。"
  }
}

variable "waf_rate_limit_evaluation_window_sec" {
  description = "WAF のレートベースルールの評価ウィンドウ(秒)。60、120、300、600 のいずれか"
  type        = number
  default     = 300

  validation {
    condition     = contains([60, 120, 300, 600], var.waf_rate_limit_evaluation_window_sec)
    error_message = "waf_rate_limit_evaluation_window_sec には 60、120、300、600 のいずれかを指定する。"
  }
}
