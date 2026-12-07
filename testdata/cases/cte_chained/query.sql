-- name: ListProducts :many
-- paginate: price
WITH matching AS (
    SELECT * FROM products WHERE shop_id = @shop_id
), priced AS (
    SELECT * FROM matching WHERE price >= @min_price
)
SELECT * FROM priced;
