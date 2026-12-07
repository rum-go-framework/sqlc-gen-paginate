-- name: ListProducts :many
-- paginate: price
WITH matching AS MATERIALIZED (
    SELECT * FROM products WHERE shop_id = @shop_id
)
SELECT * FROM matching;
