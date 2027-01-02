-- アプリの表を置くスキーマ。Aurora DSQL では public を admin だけが扱うため、
-- Lambda が使うロール(orders_api)に権限を渡せるよう、専用のスキーマに分ける。
CREATE SCHEMA IF NOT EXISTS app;
