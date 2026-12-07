-- name: ListProducts :many
-- paginate: price
SELECT p.id, related.id, p.price
FROM products AS p JOIN products AS related ON p.shop_id = related.shop_id;
