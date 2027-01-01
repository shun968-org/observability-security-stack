-- 最初のスキーマ。users、user_groups、schema_migrations を作る。
CREATE TABLE IF NOT EXISTS schema_migrations (
    version TEXT PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS users (
    email TEXT PRIMARY KEY,
    role TEXT NOT NULL CHECK (role IN ('admin','manager','operator','viewer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 1 人は 0 個以上のグループに所属できる。ユーザを消すと所属も消える。
CREATE TABLE IF NOT EXISTS user_groups (
    email TEXT NOT NULL REFERENCES users(email) ON DELETE CASCADE,
    group_name TEXT NOT NULL,
    PRIMARY KEY (email, group_name)
);
