-- name: ListProducts :many
-- paginate: price
SELECT p.id, p.name, p.price,
       row_number() OVER (ORDER BY p.price) AS price_rank
FROM (SELECT id, name, price FROM products ORDER BY id LIMIT 100) AS p;
