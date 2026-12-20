-- name: GetProfile :one
SELECT
    id,
    sex,
    birth_date,
    height_cm,
    goal_direction,
    goal_weight_kg,
    updated_at
FROM profile
WHERE id = 1;