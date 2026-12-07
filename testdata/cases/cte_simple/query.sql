-- name: ListProducts :many
-- paginate: price
WITH matching AS (
    SELECT * FROM products WHERE shop_id = @shop_id
)
SELECT * FROM matching WHERE shop_id = @shop_id;
