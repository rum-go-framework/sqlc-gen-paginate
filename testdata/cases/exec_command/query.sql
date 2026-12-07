-- name: ListProducts :exec
-- paginate: price
DELETE FROM products WHERE id = @id;
