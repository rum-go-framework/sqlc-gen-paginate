-- name: ListProducts :one
-- paginate: price
SELECT * FROM products WHERE id = @id;
