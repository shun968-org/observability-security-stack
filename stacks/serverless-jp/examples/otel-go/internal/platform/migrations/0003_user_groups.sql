-- ユーザとグループの所属。Aurora DSQL は外部キーを使えないため、
-- ユーザを消すときはアプリが所属も消す。
CREATE TABLE IF NOT EXISTS app.user_groups (
    email TEXT NOT NULL,
    group_name TEXT NOT NULL,
    PRIMARY KEY (email, group_name)
);
