-- name: ListProducts :many
-- paginate: price
SELECT * FROM products
WHERE shop_id = $1
  AND name <> 'it''s $1 ORDER BY LIMIT; sqlc.arg(ignored)'
  AND name <> E'\' $1 ORDER BY LIMIT;'
  AND name <> $$$1 ORDER BY LIMIT;$$
  AND name <> $tag$$1 ORDER BY LIMIT;$tag$
  /* $1 ORDER BY LIMIT; sqlc.narg(ignored) */
  -- $1 ORDER BY LIMIT; sqlc.arg(ignored)
  AND id > 0;
