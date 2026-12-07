-- name: ListProducts :many
-- paginate: price
SELECT * FROM products WHERE note = $1;
