variable "api_desired_count" {
  description = "API の ECS サービスのタスク数。2 つの AZ に 1 つずつ置く"
  type        = number
  default     = 2

  validation {
    condition     = var.api_desired_count >= 1
    error_message = "api_desired_count には 1 以上の値を指定する。"
  }
}

variable "api_image" {
  description = "API のコンテナイメージ。null なら ECR リポジトリの api_image_tag のタグを使う"
  type        = string
  default     = null
}

variable "api_image_tag" {
  description = "API のイメージのタグ。ECR はイミュータブルなので、push のたびに新しいタグにする"
  type        = string
  default     = "v0.1.0"
}

variable "bastion_enabled" {
  description = "DB の中身を調べる踏み台(SSM のポート転送)と、踏み台だけが使う SSM の VPC エンドポイント 3 種を作るかどうか。調べるときだけ true にし、終わったら false に戻す"
  type        = bool
  default     = false
}

variable "collector_image" {
  description = "ADOT Collector のサイドカーのイメージ。null なら ECR のプルスルーキャッシュの collector_image_tag のタグを使う"
  type        = string
  default     = null
}

variable "collector_image_tag" {
  description = "ADOT Collector のイメージのバージョン。latest は使わない"
  type        = string
  default     = "v0.52.0"
}

variable "db_engine_version" {
  description = "RDS PostgreSQL のバージョン。メジャーバージョンだけを指定し、マイナーバージョンは RDS に任せる"
  type        = string
  default     = "17"
}

variable "db_instance_class" {
  description = "RDS のインスタンスクラス"
  type        = string
  default     = "db.t4g.micro"
}

variable "domain_name" {
  description = "ALB に付けるドメイン名。Route 53 で登録したドメインで、同じ名前のパブリックホストゾーンがあること"
  type        = string
}

variable "initial_admin_email" {
  description = "最初の admin ユーザとして投入するメールアドレス。アプリは users テーブルが空のときだけ使う。null なら投入しない"
  type        = string
  default     = null
}

variable "local_port" {
  description = "ポート転送で手元の PC に開くポート番号。PC 上の PostgreSQL と重ならない番号にする"
  type        = number
  default     = 15432

  validation {
    condition     = var.local_port >= 1024 && var.local_port <= 65535
    error_message = "local_port には 1024 から 65535 の値を指定する。"
  }
}

variable "multi_az" {
  description = "RDS を Multi-AZ にするかどうか。本番は true、検証は費用を抑えて false にする"
  type        = bool
  default     = false
}

variable "oidc_proxy_instance_type" {
  description = "ALB の公開鍵を取るプロキシのインスタンスクラス。Graviton の小さいものにする"
  type        = string
  default     = "t4g.nano"
}

variable "slack_channel_id" {
  description = "通知先の Slack チャンネル ID(例: C07EZ1ABC23)"
  type        = string
}

variable "slack_team_id" {
  description = "認可済みの Slack ワークスペース ID(例: T07EA123LEP)"
  type        = string
}

variable "vpc_cidr" {
  description = "VPC の CIDR ブロック。/16 を想定し、ここから /24 のサブネットを切り出す"
  type        = string
  default     = "10.20.0.0/16"
}

variable "web_desired_count" {
  description = "Web の ECS サービスのタスク数。2 つの AZ に 1 つずつ置く"
  type        = number
  default     = 2

  validation {
    condition     = var.web_desired_count >= 1
    error_message = "web_desired_count には 1 以上の値を指定する。"
  }
}

variable "web_image" {
  description = "Web のコンテナイメージ。null なら ECR リポジトリの web_image_tag のタグを使う"
  type        = string
  default     = null
}

variable "web_image_tag" {
  description = "Web のイメージのタグ。ECR はイミュータブルなので、push のたびに新しいタグにする"
  type        = string
  default     = "v0.1.0"
}
