-- name: ListEvents :many
-- paginate: state, opens_on, label, starts_at, active, priority, score, recorded_at, external_id, description
SELECT * FROM events;
