CREATE TABLE products (
    id bigint PRIMARY KEY,
    shop_id bigint NOT NULL,
    name text NOT NULL,
    price numeric NOT NULL,
    note text
);
