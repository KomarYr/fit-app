-- +goose Up
CREATE TABLE snapshots (
    id                bigint       GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    taken_at          timestamptz  NOT NULL,
    weight_kg         numeric(5,1) NOT NULL CHECK (weight_kg > 0 AND weight_kg <= 500),
    impedance_ohm     numeric(5,1) CHECK (impedance_ohm > 0 AND impedance_ohm <= 5000),
    impedance_low_ohm numeric(5,1) CHECK (impedance_low_ohm > 0 AND impedance_low_ohm <= 5000),
    scale_profile_id  smallint     CHECK (scale_profile_id BETWEEN 1 AND 8),
    composition       jsonb        CHECK (composition IS NULL OR jsonb_typeof(composition) = 'object'),
    formula_version   text         CHECK (formula_version IS NULL OR length(formula_version) > 0),
    note              text         NOT NULL DEFAULT '',
    created_at        timestamptz  NOT NULL DEFAULT now(),
    CHECK ((composition IS NULL) = (formula_version IS NULL))
);

-- The dashboard reads newest-first; the index matches that order.
CREATE INDEX snapshots_taken_at_idx ON snapshots (taken_at DESC, id DESC);

-- +goose Down
DROP TABLE snapshots;
