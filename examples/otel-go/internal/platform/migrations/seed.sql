-- ローカル開発用のサンプルユーザ。本番のマイグレーションには含めない。
-- -seed を付けて起動したときだけ適用する。何度適用しても重複しない。
INSERT INTO users (email, role) VALUES
    ('admin@example.com', 'admin'),
    ('manager@example.com', 'manager'),
    ('operator@example.com', 'operator'),
    ('viewer@example.com', 'viewer')
ON CONFLICT (email) DO NOTHING;

INSERT INTO user_groups (email, group_name) VALUES
    ('manager@example.com', 'sales'),
    ('operator@example.com', 'sales'),
    ('viewer@example.com', 'sales'),
    ('viewer@example.com', 'support')
ON CONFLICT (email, group_name) DO NOTHING;
