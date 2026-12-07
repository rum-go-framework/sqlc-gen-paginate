-- name: ListProducts :many
-- paginate: price
SELECT * FROM products WHERE shop_id = @page_size;
