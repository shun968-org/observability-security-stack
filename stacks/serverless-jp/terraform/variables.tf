variable "adot_collector_layer_arn" {
  description = "ADOT の Lambda レイヤー(Collector の拡張機能、arm64)の ARN。東京リージョンの公式のレイヤーを指定する"
  type        = string
  default     = "arn:aws:lambda:ap-northeast-1:901920570463:layer:aws-otel-collector-arm64-ver-1-166-0:1"
}

variable "api_4xx_alarm_threshold" {
  description = "API Gateway の 4XX(5 分間の合計)がこの値を超えたらアラームにする"
  type        = number
  default     = 100

  validation {
    condition     = var.api_4xx_alarm_threshold > 0
    error_message = "api_4xx_alarm_threshold には 0 より大きい値を指定する。"
  }
}

variable "api_memory_mb" {
  description = "API の Lambda のメモリ(MB)。ADOT の Collector も同じ実行環境で動く"
  type        = number
  default     = 512

  validation {
    condition     = var.api_memory_mb >= 128 && var.api_memory_mb <= 10240
    error_message = "api_memory_mb には 128 から 10240 の値を指定する。"
  }
}

variable "api_requests_alarm_threshold" {
  description = "API Gateway のリクエスト数(5 分間の合計)がこの値を超えたらアラームにする"
  type        = number
  default     = 1200

  validation {
    condition     = var.api_requests_alarm_threshold > 0
    error_message = "api_requests_alarm_threshold には 0 より大きい値を指定する。"
  }
}

variable "api_throttle_burst" {
  description = "API のスロットリングの burst。ステージの既定値にもなる"
  type        = number
  default     = 10

  validation {
    condition     = var.api_throttle_burst >= 1
    error_message = "api_throttle_burst には 1 以上の値を指定する。"
  }
}

variable "api_timeout_seconds" {
  description = "API の Lambda のタイムアウト(秒)。API Gateway の統合のタイムアウト(29 秒)以下にする"
  type        = number
  default     = 15

  validation {
    condition     = var.api_timeout_seconds >= 1 && var.api_timeout_seconds <= 29
    error_message = "api_timeout_seconds には 1 から 29 の値を指定する。"
  }
}

variable "budget_notification_emails" {
  description = "予算の通知を受け取るメールアドレス。空なら Slack だけに通知する"
  type        = list(string)
  default     = []
}

variable "daily_budget_usd" {
  description = "日額の予算(USD)。アカウント全体の費用で判定する"
  type        = number
  default     = 5

  validation {
    condition     = var.daily_budget_usd > 0
    error_message = "daily_budget_usd には 0 より大きい値を指定する。"
  }
}

variable "dsql_dpu_alarm_threshold" {
  description = "Aurora DSQL の TotalDPU(1 時間の合計)がこの値を超えたらアラームにする"
  type        = number
  default     = 1000

  validation {
    condition     = var.dsql_dpu_alarm_threshold > 0
    error_message = "dsql_dpu_alarm_threshold には 0 より大きい値を指定する。"
  }
}

variable "dsql_max_conns" {
  description = "API の Lambda の実行環境ごとの DSQL の最大接続数(ADR-0001)"
  type        = number
  default     = 2

  validation {
    condition     = var.dsql_max_conns >= 1 && var.dsql_max_conns <= 3
    error_message = "dsql_max_conns には 1 から 3 の値を指定する。"
  }
}

variable "enable_grafana" {
  description = "Amazon Managed Grafana のワークスペースを作るか。作るには IAM Identity Center が要る"
  type        = bool
  default     = true
}

variable "enable_lambda_reserved_concurrency" {
  description = "API と静的配信の Lambda に同時実行を予約するか。同時実行の上限が足りないアカウントでは false にする。false にすると、費用と DSQL への接続数を抑えるのはスロットリングだけになる"
  type        = bool
  default     = true
}

variable "estimated_charges_alarm_usd" {
  description = "当月の概算料金(USD、アカウント全体)がこの値を超えたらアラームにする。同じ月にほかの構成の費用があれば上げる"
  type        = number
  default     = 20

  validation {
    condition     = var.estimated_charges_alarm_usd > 0
    error_message = "estimated_charges_alarm_usd には 0 より大きい値を指定する。"
  }
}

variable "hosted_zone_name" {
  description = "Route 53 のパブリックホストゾーンの名前(例: example.link)"
  type        = string
}

variable "lambda_dist_dir" {
  description = "Lambda のパッケージ(zip)を置くディレクトリ。scripts/build-lambda.sh で作る"
  type        = string
  default     = "../examples/otel-go/dist"
}

variable "lambda_reserved_concurrency" {
  description = "API と静的配信の Lambda の予約同時実行数(それぞれ)。この値の 2 倍に 100 を足した数以上の同時実行の上限がアカウントに要る"
  type        = number
  default     = 5

  validation {
    condition     = var.lambda_reserved_concurrency >= 1 && var.lambda_reserved_concurrency <= 100
    error_message = "lambda_reserved_concurrency には 1 から 100 の値を指定する。"
  }
}

variable "monthly_budget_usd" {
  description = "月額の予算(USD)。アカウント全体の費用で判定する"
  type        = number
  default     = 50

  validation {
    condition     = var.monthly_budget_usd > 0
    error_message = "monthly_budget_usd には 0 より大きい値を指定する。"
  }
}

variable "slack_channel_id" {
  description = "通知先の Slack チャンネルの ID"
  type        = string
}

variable "slack_team_id" {
  description = "認可済みの Slack ワークスペースの ID"
  type        = string
}

variable "static_throttle_burst" {
  description = "静的配信のスロットリングの burst。画面の初回表示で複数のファイルを同時に取る分を見込む"
  type        = number
  default     = 20

  validation {
    condition     = var.static_throttle_burst >= 1
    error_message = "static_throttle_burst には 1 以上の値を指定する。"
  }
}

variable "subdomain" {
  description = "画面と API のホスト名の、ホストゾーンより前の部分。ほかの構成が使う名前と重ねない"
  type        = string
  default     = "jp"

  validation {
    condition     = can(regex("^[a-z0-9]([a-z0-9-]*[a-z0-9])?$", var.subdomain))
    error_message = "subdomain には英小文字、数字、ハイフンだけの 1 つのラベルを指定する。"
  }
}

variable "throttle_rate" {
  description = "1 秒あたりのリクエスト数の上限。静的配信の 2 つのルートと API のそれぞれに効く"
  type        = number
  default     = 5

  validation {
    condition     = var.throttle_rate > 0
    error_message = "throttle_rate には 0 より大きい値を指定する。"
  }
}

variable "waf_allowed_ipv4_cidrs" {
  description = "WAF のすべてのルールを飛ばす IPv4 の CIDR。管理用の最小限にする"
  type        = list(string)
  default     = []
}

variable "waf_allowed_ipv6_cidrs" {
  description = "WAF のすべてのルールを飛ばす IPv6 の CIDR。管理用の最小限にする"
  type        = list(string)
  default     = []
}

variable "waf_blocked_alarm_threshold" {
  description = "WAF がブロックした数(5 分間の合計)がこの値を超えたらアラームにする"
  type        = number
  default     = 100

  validation {
    condition     = var.waf_blocked_alarm_threshold > 0
    error_message = "waf_blocked_alarm_threshold には 0 より大きい値を指定する。"
  }
}

variable "waf_managed_rules_mode" {
  description = "WAF のマネージドルールの動作。最初は count で誤検知がないことを確かめ、block に切り替える"
  type        = string
  default     = "block"

  validation {
    condition     = contains(["block", "count"], var.waf_managed_rules_mode)
    error_message = "waf_managed_rules_mode には block か count を指定する。"
  }
}

variable "waf_rate_limit" {
  description = "1 つの送信元 IP から 300 秒間に受け付けるリクエスト数。超えるとブロックする"
  type        = number
  default     = 200

  validation {
    condition     = var.waf_rate_limit >= 10
    error_message = "waf_rate_limit には 10 以上の値を指定する。"
  }
}
