-- name: GetTapeMeasurement :one
-- One tape row per Monday week_start. Columns are explicit so generated types
-- stay stable when the table gains a column.
SELECT
    id,
    week_start,
    measured_on,
    neck_cm,
    waist_cm,
    hip_cm,
    formula_sex,
    height_cm_used,
    formula_version,
    body_fat_pct,
    created_at,
    updated_at
FROM tape_measurements
WHERE week_start = $1;

-- name: UpsertTapeMeasurement :one
-- Corrections replace the raw measurements and the frozen formula fields for
-- that week. created_at is kept; updated_at is refreshed.
INSERT INTO tape_measurements (
    week_start, measured_on, neck_cm, waist_cm, hip_cm,
    formula_sex, height_cm_used, formula_version, body_fat_pct
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (week_start) DO UPDATE SET
    measured_on = EXCLUDED.measured_on,
    neck_cm = EXCLUDED.neck_cm,
    waist_cm = EXCLUDED.waist_cm,
    hip_cm = EXCLUDED.hip_cm,
    formula_sex = EXCLUDED.formula_sex,
    height_cm_used = EXCLUDED.height_cm_used,
    formula_version = EXCLUDED.formula_version,
    body_fat_pct = EXCLUDED.body_fat_pct,
    updated_at = now()
RETURNING
    id,
    week_start,
    measured_on,
    neck_cm,
    waist_cm,
    hip_cm,
    formula_sex,
    height_cm_used,
    formula_version,
    body_fat_pct,
    created_at,
    updated_at;
