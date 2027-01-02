# 利用者の認証(ADR-0009、ADR-0012)。アカウントは管理者だけが作る。
# ホストされたログイン画面は使わないので、ドメイン(aws_cognito_user_pool_domain)は作らない。
resource "aws_cognito_user_pool" "this" {
  name           = local.name
  user_pool_tier = "ESSENTIALS"

  username_attributes      = ["email"]
  auto_verified_attributes = ["email"]

  username_configuration {
    case_sensitive = false
  }

  # 誰でもサインアップできると、大量の登録で費用(MAU)が増える(ADR-0008)。
  admin_create_user_config {
    allow_admin_create_user_only = true
  }

  password_policy {
    minimum_length                   = 12
    require_lowercase                = true
    require_uppercase                = true
    require_numbers                  = true
    require_symbols                  = true
    temporary_password_validity_days = 3
  }

  # パスワードの再設定も管理者が行う。
  account_recovery_setting {
    recovery_mechanism {
      name     = "admin_only"
      priority = 1
    }
  }

  # API は確認済みの email でユーザを見分ける。変更した email は、確認が済むまで反映しない。
  user_attribute_update_settings {
    attributes_require_verification_before_update = ["email"]
  }

  # 検証が終わったら terraform destroy で消せるようにする。
  deletion_protection = "INACTIVE"
}

resource "aws_cognito_user_pool_client" "spa" {
  name         = "${local.name}-spa"
  user_pool_id = aws_cognito_user_pool.this.id

  # ブラウザに置くコードは秘密を持てない。
  generate_secret = false

  # パスワードを送るフロー(USER_PASSWORD_AUTH など)は許可しない。
  explicit_auth_flows = ["ALLOW_USER_SRP_AUTH", "ALLOW_REFRESH_TOKEN_AUTH"]

  # 登録がないメールアドレスでも、パスワードの間違いと同じエラーを返す。
  prevent_user_existence_errors = "ENABLED"
  enable_token_revocation       = true

  id_token_validity      = 60
  access_token_validity  = 60
  refresh_token_validity = 12
  token_validity_units {
    id_token      = "minutes"
    access_token  = "minutes"
    refresh_token = "hours"
  }

  # email は API がユーザを見分ける鍵なので、利用者自身には書き換えさせない。
  # write_attributes を省くとすべての属性を書けるため、使わない name だけを書ける属性として挙げる。
  read_attributes  = ["email", "email_verified", "name"]
  write_attributes = ["name"]
}
