-- name: WalkTree :many
-- paginate: name
WITH RECURSIVE tree AS (
    SELECT n.id, n.parent_id, n.name FROM nodes AS n WHERE n.id = @root_id
    UNION ALL
    SELECT n.id, n.parent_id, n.name FROM nodes AS n
    JOIN tree AS t ON n.parent_id = t.id
)
SELECT tree.id, tree.parent_id, tree.name FROM tree;
