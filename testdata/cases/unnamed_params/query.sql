-- name: ListProducts :many
-- paginate: price
SELECT * FROM products WHERE $1::bigint > 0;
