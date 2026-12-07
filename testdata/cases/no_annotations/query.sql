-- name: ListProducts :many
SELECT * FROM products WHERE shop_id = @shop_id;
