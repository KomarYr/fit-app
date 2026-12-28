-- name: GetProfile :one
-- The profile table is a singleton: id = 1 is the only row. Keep the column
-- list explicit so generated field types stay stable when a column is added.
SELECT
    id,
    sex,
    birth_date,
    height_cm,
    goal_direction,
    goal_weight_kg,
    updated_at, 
    timezone
FROM profile
WHERE id = 1;

-- name: UpsertProfile :exec
-- The settings form replaces the singleton row. id = 1 is the only valid id;
-- updated_at is refreshed on both insert and replace.
INSERT INTO profile (
    id, sex, birth_date, height_cm, goal_direction, goal_weight_kg, timezone
) VALUES (1, $1, $2, $3, $4, $5, $6)
ON CONFLICT (id) DO UPDATE SET
    sex = EXCLUDED.sex,
    birth_date = EXCLUDED.birth_date,
    height_cm = EXCLUDED.height_cm,
    goal_direction = EXCLUDED.goal_direction,
    goal_weight_kg = EXCLUDED.goal_weight_kg,
    timezone = EXCLUDED.timezone,
    updated_at = now();
