-- name: ListProducts :many
-- paginate: price
SELECT * FROM products WHERE shop_id = $1 OR shop_id = $2;
