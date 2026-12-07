-- name: ListProducts :many
-- paginate: price
SELECT * FROM products FETCH FIRST 5 ROWS ONLY;
