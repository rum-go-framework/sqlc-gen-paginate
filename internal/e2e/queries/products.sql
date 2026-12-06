-- name: ListProducts :many
-- paginate: price, name
SELECT * FROM products WHERE shop_id = @shop_id;

-- name: ListProductSummaries :many
-- paginate: price
SELECT id, name, price FROM products
WHERE shop_id = @shop_id
  AND (sqlc.narg(min_price)::numeric IS NULL OR price >= sqlc.narg(min_price));

-- name: ListAllProducts :many
-- paginate: created_at
SELECT * FROM products;
