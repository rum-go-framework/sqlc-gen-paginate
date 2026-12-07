-- name: ListProducts :many
-- paginate: price, name
SELECT * FROM products WHERE shop_id = @shop_id;
