-- ユーザの表。Aurora DSQL は主キーが必須で、トリガーと外部キーを使えないため、
-- updated_at はアプリが更新する。
CREATE TABLE IF NOT EXISTS app.users (
    email TEXT PRIMARY KEY,
    role TEXT NOT NULL CHECK (role IN ('admin','manager','operator','viewer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
