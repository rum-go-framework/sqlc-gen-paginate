-- name: ListProducts :many
-- paginate: price
SELECT * FROM products WHERE shop_id = @shop_id OR id = @shop_id;
