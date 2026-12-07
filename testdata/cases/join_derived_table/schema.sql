CREATE TABLE products (
    id bigint PRIMARY KEY,
    shop_id bigint NOT NULL,
    name text NOT NULL,
    price numeric NOT NULL,
    note text
);
CREATE TABLE discounts (
    product_id bigint PRIMARY KEY REFERENCES products (id),
    code text NOT NULL
);
