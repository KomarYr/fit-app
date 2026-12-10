-- +goose Up
CREATE TABLE profile (
    id             smallint     PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    sex            text         NOT NULL CHECK (sex IN ('m', 'f', 'x')),
    birth_date     date         NOT NULL,
    height_cm      smallint     NOT NULL CHECK (height_cm BETWEEN 30 AND 250),
    goal_direction text         NOT NULL DEFAULT 'maintain'
                                CHECK (goal_direction IN ('lose', 'maintain', 'gain')),
    goal_weight_kg numeric(5,1) CHECK (goal_weight_kg > 0),
    updated_at     timestamptz  NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE profile;
