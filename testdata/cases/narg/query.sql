-- name: ListProducts :many
-- paginate: price
SELECT * FROM products
WHERE sqlc.narg(shop_id)::bigint IS NULL OR shop_id = sqlc.narg(shop_id);
