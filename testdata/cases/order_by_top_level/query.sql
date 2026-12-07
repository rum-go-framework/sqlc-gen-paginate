-- name: ListProducts :many
-- paginate: price
SELECT * FROM products
ORDER
BY price;
