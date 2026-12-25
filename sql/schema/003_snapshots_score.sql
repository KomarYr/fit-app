-- +goose Up
ALTER TABLE snapshots
    ADD COLUMN score smallint CHECK (score BETWEEN 0 AND 100),
    ADD COLUMN score_parts jsonb CHECK (score_parts IS NULL OR jsonb_typeof(score_parts) = 'object');

ALTER TABLE snapshots
    ADD CONSTRAINT snapshots_score_pair_ck
        CHECK ((score IS NULL) = (score_parts IS NULL));

-- +goose Down
ALTER TABLE snapshots
    DROP CONSTRAINT snapshots_score_pair_ck,
    DROP COLUMN score_parts,
    DROP COLUMN score;