-- sqlc types sum(numeric) as bigint and cannot infer a parameter compared with
-- a CTE column: both need explicit casts, or the cursor key is truncated.
-- name: ListTopCustomers :many
-- paginate: spent
WITH spending AS (
    SELECT customer_id AS id, sum(total)::numeric AS spent, count(*) AS order_count
    FROM orders
    WHERE created_at >= @since
    GROUP BY customer_id
)
SELECT id, spent, order_count FROM spending WHERE order_count >= sqlc.arg(min_orders)::bigint;
