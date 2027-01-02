-- 注文の表。id は UUID を DSQL の gen_random_uuid() で作る。
CREATE TABLE IF NOT EXISTS app.orders (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    item TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
