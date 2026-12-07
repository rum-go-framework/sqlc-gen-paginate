-- name: ListProducts :many
-- paginate: code
SELECT p.id, p.name, discounts.code
FROM products AS p
JOIN (SELECT product_id, code FROM discounts) AS discounts ON discounts.product_id = p.id;
