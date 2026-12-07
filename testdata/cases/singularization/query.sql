-- name: ListCategories :many
-- paginate: name
SELECT * FROM categories;

-- name: ListPeople :many
-- paginate: name
SELECT * FROM people;
