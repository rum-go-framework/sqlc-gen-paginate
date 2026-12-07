-- name: ListProducts :many
-- paginate: price
SELECT a.* FROM products AS a WHERE a.shop_id = @shop_id
UNION ALL
SELECT b.* FROM products AS b WHERE b.shop_id = @other_shop_id
ORDER BY price;
