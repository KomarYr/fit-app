-- +goose Up
ALTER TABLE profile
    ADD COLUMN timezone text NOT NULL DEFAULT 'UTC';

ALTER TABLE snapshots
    ADD COLUMN week_start date;

-- Backfill once using the profile timezone at migration time. The profile
-- column already has its default UTC above, so an existing profile is UTC and
-- a missing profile falls back to UTC. AT TIME ZONE converts each instant to
-- local calendar fields first, so date_trunc('week') (Monday-based) is safe at
-- midnight and across DST.
UPDATE snapshots
SET week_start = date_trunc(
    'week',
    taken_at AT TIME ZONE COALESCE(
        (SELECT COALESCE(NULLIF(timezone, ''), 'UTC') FROM profile WHERE id = 1),
        'UTC'
    )
)::date;

ALTER TABLE snapshots
    ALTER COLUMN week_start SET NOT NULL,
    ADD CONSTRAINT snapshots_week_start_monday_ck
        CHECK (EXTRACT(ISODOW FROM week_start) = 1);

-- +goose Down
ALTER TABLE snapshots
    DROP CONSTRAINT snapshots_week_start_monday_ck,
    DROP COLUMN week_start;

ALTER TABLE profile
    DROP COLUMN timezone;
    