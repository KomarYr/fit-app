-- +goose Up
CREATE TABLE
    tape_measurements (
        id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
        week_start date NOT NULL,
        measured_on date NOT NULL,
        neck_cm numeric(5, 1) NOT NULL CHECK (neck_cm BETWEEN 0.1 AND 300),
        waist_cm numeric(5, 1) NOT NULL CHECK (waist_cm BETWEEN 0.1 AND 300),
        hip_cm numeric(5, 1) CHECK (hip_cm BETWEEN 0.1 AND 300),
        formula_sex text CHECK (formula_sex IN ('m', 'f')),
        height_cm_used smallint CHECK (height_cm_used BETWEEN 30 AND 250),
        formula_version text CHECK (
            formula_version IS NULL
            OR length(formula_version) > 0
        ),
        body_fat_pct numeric(4, 1) CHECK (body_fat_pct BETWEEN 2 AND 80),
        created_at timestamptz NOT NULL DEFAULT now(),
        updated_at timestamptz NOT NULL DEFAULT now(),
        CONSTRAINT tape_measurements_week_start_key UNIQUE (week_start),
        CONSTRAINT tape_measurements_week_start_monday_ck CHECK (
            EXTRACT(
                ISODOW
                FROM
                    week_start
            ) = 1
        ),
        CONSTRAINT tape_measurements_formula_pair_ck CHECK (
            (formula_sex IS NULL) = (height_cm_used IS NULL)
            AND (formula_sex IS NULL) = (formula_version IS NULL)
            AND (formula_sex IS NULL) = (body_fat_pct IS NULL)
        ),
        CONSTRAINT tape_measurements_female_hip_ck CHECK (
            formula_sex IS DISTINCT
            FROM
                'f'
                OR hip_cm IS NOT NULL
        )
    );

-- +goose Down
DROP TABLE tape_measurements;
