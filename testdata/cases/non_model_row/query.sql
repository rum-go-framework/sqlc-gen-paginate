-- name: ListProducts :many
-- paginate: price, name
SELECT id, name, price FROM products WHERE shop_id = @shop_id;
