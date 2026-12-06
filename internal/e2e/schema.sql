CREATE TABLE products (
    id bigserial PRIMARY KEY,
    shop_id bigint NOT NULL,
    name text NOT NULL,
    price numeric(10,2) NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    note text
);

CREATE INDEX products_shop_price_id_idx ON products (shop_id, price, id);
CREATE INDEX products_shop_name_id_idx ON products (shop_id, name, id);
CREATE INDEX products_created_at_id_idx ON products (created_at, id);
