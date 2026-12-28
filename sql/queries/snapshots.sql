-- name: ListSnapshots :many
-- The dashboard reads newest-first: the first row is the latest snapshot and
-- the rest are its BMI/estimate history. Columns are explicit so generated
-- types stay stable when the table gains one.
SELECT
    id,
    taken_at,
    week_start,
    weight_kg,
    impedance_ohm,
    impedance_low_ohm,
    scale_profile_id,
    composition,
    formula_version,
    note,
    score,
    score_parts
FROM snapshots
ORDER BY taken_at DESC, id DESC
LIMIT $1::bigint;
