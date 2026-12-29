package database

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
)

func tapeDay(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func TestStoreTapeRoundTripAndUpsert(t *testing.T) {
	pool := testPool(t)
	store := New(pool)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := pool.Exec(ctx, "DELETE FROM tape_measurements"); err != nil {
		t.Fatalf("clear tape: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM tape_measurements"); err != nil {
			t.Errorf("cleanup tape: %v", err)
		}
	})

	week := tapeDay(2026, time.December, 21)
	first, err := store.SaveTape(ctx, body.TapeMeasurement{
		WeekStart:  week,
		MeasuredOn: tapeDay(2026, time.December, 23),
		NeckCm:     38,
		WaistCm:    90,
		Estimate: &body.TapeEstimate{
			FormulaSex:     body.Male,
			HeightCmUsed:   175,
			FormulaVersion: body.TapeFormulaVersion,
			BodyFatPct:     14.2,
		},
	})
	if err != nil {
		t.Fatalf("SaveTape() error = %v", err)
	}
	if first.ID <= 0 {
		t.Fatalf("saved ID = %d, want > 0", first.ID)
	}
	if got := first.WeekStart.Format("2006-01-02"); got != "2026-12-21" {
		t.Errorf("WeekStart = %s, want 2026-12-21", got)
	}
	if got := first.MeasuredOn.Format("2006-01-02"); got != "2026-12-23" {
		t.Errorf("MeasuredOn = %s, want 2026-12-23", got)
	}
	if first.NeckCm != 38 || first.WaistCm != 90 || first.HipCm != nil {
		t.Errorf("raw tape = neck %v waist %v hip %v, want 38/90/nil", first.NeckCm, first.WaistCm, first.HipCm)
	}
	wantEstimate := body.TapeEstimate{
		FormulaSex:     body.Male,
		HeightCmUsed:   175,
		FormulaVersion: body.TapeFormulaVersion,
		BodyFatPct:     14.2,
	}
	if first.Estimate == nil || *first.Estimate != wantEstimate {
		t.Errorf("Estimate = %+v, want frozen %+v", first.Estimate, wantEstimate)
	}
	if first.CreatedAt.IsZero() || first.UpdatedAt.IsZero() {
		t.Errorf("timestamps = created %v updated %v, want both set", first.CreatedAt, first.UpdatedAt)
	}

	got, err := store.Tape(ctx, week)
	if err != nil {
		t.Fatalf("Tape() error = %v", err)
	}
	if got.ID != first.ID || got.NeckCm != first.NeckCm || got.WaistCm != first.WaistCm {
		t.Errorf("Tape() = %+v, want saved row %+v", got, first)
	}
	if got.HipCm != nil {
		t.Errorf("Tape() HipCm = %v, want nil", *got.HipCm)
	}
	if got.Estimate == nil || *got.Estimate != *first.Estimate {
		t.Errorf("Tape() Estimate = %+v, want %+v", got.Estimate, first.Estimate)
	}

	time.Sleep(20 * time.Millisecond)
	hip := 105.5
	second, err := store.SaveTape(ctx, body.TapeMeasurement{
		WeekStart:  week,
		MeasuredOn: tapeDay(2026, time.December, 27),
		NeckCm:     33.4,
		WaistCm:    84.6,
		HipCm:      &hip,
		Estimate: &body.TapeEstimate{
			FormulaSex:     body.Female,
			HeightCmUsed:   165,
			FormulaVersion: body.TapeFormulaVersion,
			BodyFatPct:     17.4,
		},
	})
	if err != nil {
		t.Fatalf("SaveTape(correction) error = %v", err)
	}
	if second.ID != first.ID {
		t.Errorf("correction ID = %d, want existing ID %d", second.ID, first.ID)
	}
	if !second.CreatedAt.Equal(first.CreatedAt) {
		t.Errorf("correction CreatedAt = %v, want %v unchanged", second.CreatedAt, first.CreatedAt)
	}
	if !second.UpdatedAt.After(first.UpdatedAt) {
		t.Errorf("correction UpdatedAt = %v, want after %v", second.UpdatedAt, first.UpdatedAt)
	}

	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM tape_measurements").Scan(&count); err != nil {
		t.Fatalf("count tape rows: %v", err)
	}
	if count != 1 {
		t.Fatalf("tape row count = %d, want 1 for the week", count)
	}

	got, err = store.Tape(ctx, week)
	if err != nil {
		t.Fatalf("Tape() after correction error = %v", err)
	}
	if got.ID != first.ID {
		t.Errorf("corrected ID = %d, want %d", got.ID, first.ID)
	}
	if got.NeckCm != 33.4 || got.WaistCm != 84.6 {
		t.Errorf("corrected raw tape = neck %v waist %v, want 33.4/84.6", got.NeckCm, got.WaistCm)
	}
	if got.HipCm == nil || *got.HipCm != hip {
		t.Errorf("corrected HipCm = %v, want %v", got.HipCm, hip)
	}
	if got.Estimate == nil {
		t.Fatal("corrected Estimate = nil, want frozen estimate")
	}
	if got.Estimate.FormulaSex != body.Female || got.Estimate.HeightCmUsed != 165 || got.Estimate.BodyFatPct != 17.4 {
		t.Errorf("corrected Estimate = %+v, want female 165cm 17.4", got.Estimate)
	}
}

func TestStoreTapeUnavailableRoundTrip(t *testing.T) {
	pool := testPool(t)
	store := New(pool)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	week := tapeDay(2026, time.December, 28)
	if _, err := pool.Exec(ctx, "DELETE FROM tape_measurements WHERE week_start = $1", week); err != nil {
		t.Fatalf("clear tape week: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM tape_measurements WHERE week_start = $1", week); err != nil {
			t.Errorf("cleanup tape week: %v", err)
		}
	})

	saved, err := store.SaveTape(ctx, body.TapeMeasurement{
		WeekStart:  week,
		MeasuredOn: tapeDay(2026, time.December, 29),
		NeckCm:     33,
		WaistCm:    85,
	})
	if err != nil {
		t.Fatalf("SaveTape() error = %v", err)
	}
	if saved.HipCm != nil || saved.Estimate != nil {
		t.Errorf("saved optional fields = hip %v estimate %+v, want nil/nil", saved.HipCm, saved.Estimate)
	}

	got, err := store.Tape(ctx, week)
	if err != nil {
		t.Fatalf("Tape() error = %v", err)
	}
	if got.HipCm != nil || got.Estimate != nil {
		t.Errorf("Tape() optional fields = hip %v estimate %+v, want nil/nil", got.HipCm, got.Estimate)
	}

	if _, err := store.Tape(ctx, tapeDay(2027, time.January, 4)); !errors.Is(err, body.ErrTapeNotFound) {
		t.Fatalf("Tape(missing) error = %v, want ErrTapeNotFound", err)
	}
}

func TestStoreTapeRejectsBadInput(t *testing.T) {
	pool := testPool(t)
	store := New(pool)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	week := tapeDay(2026, time.December, 21)
	badHip := 0.0
	validEstimate := body.TapeEstimate{
		FormulaSex:     body.Male,
		HeightCmUsed:   175,
		FormulaVersion: body.TapeFormulaVersion,
		BodyFatPct:     14.2,
	}
	femaleNoHip := body.TapeEstimate{
		FormulaSex:     body.Female,
		HeightCmUsed:   165,
		FormulaVersion: body.TapeFormulaVersion,
		BodyFatPct:     17.4,
	}
	badSex := validEstimate
	badSex.FormulaSex = body.Unspecified
	badHeight := validEstimate
	badHeight.HeightCmUsed = 29
	badVersion := validEstimate
	badVersion.FormulaVersion = ""
	badPct := validEstimate
	badPct.BodyFatPct = 81

	base := body.TapeMeasurement{
		WeekStart:  week,
		MeasuredOn: tapeDay(2026, time.December, 23),
		NeckCm:     38,
		WaistCm:    90,
	}
	tests := []struct {
		name    string
		mutate  func(*body.TapeMeasurement)
		wantErr error
	}{
		{name: "zero week start", mutate: func(m *body.TapeMeasurement) { m.WeekStart = time.Time{} }, wantErr: body.ErrInvalidWeekStart},
		{name: "tuesday week start", mutate: func(m *body.TapeMeasurement) { m.WeekStart = tapeDay(2026, time.December, 22) }, wantErr: body.ErrInvalidWeekStart},
		{name: "zero measured on", mutate: func(m *body.TapeMeasurement) { m.MeasuredOn = time.Time{} }},
		{name: "zero neck", mutate: func(m *body.TapeMeasurement) { m.NeckCm = 0 }, wantErr: body.ErrInvalidMeasurement},
		{name: "negative waist", mutate: func(m *body.TapeMeasurement) { m.WaistCm = -1 }, wantErr: body.ErrInvalidMeasurement},
		{name: "zero hip", mutate: func(m *body.TapeMeasurement) { m.HipCm = &badHip }, wantErr: body.ErrInvalidMeasurement},
		{name: "invalid estimate sex", mutate: func(m *body.TapeMeasurement) { m.Estimate = &badSex }},
		{name: "female estimate without hip", mutate: func(m *body.TapeMeasurement) { m.Estimate = &femaleNoHip }},
		{name: "invalid estimate height", mutate: func(m *body.TapeMeasurement) { m.Estimate = &badHeight }},
		{name: "empty estimate version", mutate: func(m *body.TapeMeasurement) { m.Estimate = &badVersion }},
		{name: "implausible body fat", mutate: func(m *body.TapeMeasurement) { m.Estimate = &badPct }},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tape := base
			tc.mutate(&tape)
			if _, err := store.SaveTape(ctx, tape); err == nil {
				t.Fatalf("SaveTape() error = nil, want error")
			} else if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("SaveTape() error = %v, want %v", err, tc.wantErr)
			}
		})
	}

	if _, err := store.Tape(ctx, tapeDay(2026, time.December, 22)); !errors.Is(err, body.ErrInvalidWeekStart) {
		t.Fatalf("Tape(Tuesday) error = %v, want ErrInvalidWeekStart", err)
	}
}

func TestMigration005TapeTableAndConstraints(t *testing.T) {
	up, down := migration005Statements(t)

	t.Run("up creates constrained tape table", func(t *testing.T) {
		pool := testPool(t)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tx := beginTempMigration(t, pool, ctx)
		defer func() { _ = tx.Rollback(ctx) }()
		runMigrationStatements(t, tx, ctx, up)

		if _, err := tx.Exec(ctx, `
			INSERT INTO tape_measurements (week_start, measured_on, neck_cm, waist_cm)
			VALUES ('2026-12-21', '2026-12-23', 38, 90)`); err != nil {
			t.Fatalf("insert raw tape row: %v", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO tape_measurements (
				week_start, measured_on, neck_cm, waist_cm, hip_cm,
				formula_sex, height_cm_used, formula_version, body_fat_pct
			) VALUES (
				'2026-12-28', '2026-12-30', 33, 85, 105,
				'f', 165, 'navy-v1', 17.4
			)`); err != nil {
			t.Fatalf("insert complete female tape row: %v", err)
		}

		badInserts := []struct {
			name string
			sql  string
		}{
			{
				name: "duplicate week",
				sql: `INSERT INTO tape_measurements (week_start, measured_on, neck_cm, waist_cm)
					VALUES ('2026-12-21', '2026-12-24', 39, 91)`,
			},
			{
				name: "tuesday week start",
				sql: `INSERT INTO tape_measurements (week_start, measured_on, neck_cm, waist_cm)
					VALUES ('2026-12-22', '2026-12-23', 38, 90)`,
			},
			{
				name: "missing measured_on",
				sql:  `INSERT INTO tape_measurements (week_start, neck_cm, waist_cm) VALUES ('2027-01-04', 38, 90)`,
			},
			{
				name: "zero neck",
				sql: `INSERT INTO tape_measurements (week_start, measured_on, neck_cm, waist_cm)
					VALUES ('2027-01-04', '2027-01-05', 0, 90)`,
			},
			{
				name: "waist over max",
				sql: `INSERT INTO tape_measurements (week_start, measured_on, neck_cm, waist_cm)
					VALUES ('2027-01-04', '2027-01-05', 38, 300.1)`,
			},
			{
				name: "zero hip",
				sql: `INSERT INTO tape_measurements (week_start, measured_on, neck_cm, waist_cm, hip_cm)
					VALUES ('2027-01-04', '2027-01-05', 38, 90, 0)`,
			},
			{
				name: "formula sex without pair",
				sql: `INSERT INTO tape_measurements (week_start, measured_on, neck_cm, waist_cm, formula_sex)
					VALUES ('2027-01-04', '2027-01-05', 38, 90, 'm')`,
			},
			{
				name: "height without pair",
				sql: `INSERT INTO tape_measurements (week_start, measured_on, neck_cm, waist_cm, height_cm_used)
					VALUES ('2027-01-04', '2027-01-05', 38, 90, 175)`,
			},
			{
				name: "formula version without pair",
				sql: `INSERT INTO tape_measurements (week_start, measured_on, neck_cm, waist_cm, formula_version)
					VALUES ('2027-01-04', '2027-01-05', 38, 90, 'navy-v1')`,
			},
			{
				name: "body fat without pair",
				sql: `INSERT INTO tape_measurements (week_start, measured_on, neck_cm, waist_cm, body_fat_pct)
					VALUES ('2027-01-04', '2027-01-05', 38, 90, 14.2)`,
			},
			{
				name: "invalid formula sex x",
				sql: `INSERT INTO tape_measurements (
						week_start, measured_on, neck_cm, waist_cm, hip_cm,
						formula_sex, height_cm_used, formula_version, body_fat_pct
					) VALUES ('2027-01-04', '2027-01-05', 38, 90, 100, 'x', 175, 'navy-v1', 14.2)`,
			},
			{
				name: "female estimate without hip",
				sql: `INSERT INTO tape_measurements (
						week_start, measured_on, neck_cm, waist_cm,
						formula_sex, height_cm_used, formula_version, body_fat_pct
					) VALUES ('2027-01-04', '2027-01-05', 33, 85, 'f', 165, 'navy-v1', 17.4)`,
			},
			{
				name: "formula height below range",
				sql: `INSERT INTO tape_measurements (
						week_start, measured_on, neck_cm, waist_cm,
						formula_sex, height_cm_used, formula_version, body_fat_pct
					) VALUES ('2027-01-04', '2027-01-05', 38, 90, 'm', 29, 'navy-v1', 14.2)`,
			},
			{
				name: "empty formula version",
				sql: `INSERT INTO tape_measurements (
						week_start, measured_on, neck_cm, waist_cm,
						formula_sex, height_cm_used, formula_version, body_fat_pct
					) VALUES ('2027-01-04', '2027-01-05', 38, 90, 'm', 175, '', 14.2)`,
			},
			{
				name: "body fat below range",
				sql: `INSERT INTO tape_measurements (
						week_start, measured_on, neck_cm, waist_cm,
						formula_sex, height_cm_used, formula_version, body_fat_pct
					) VALUES ('2027-01-04', '2027-01-05', 38, 90, 'm', 175, 'navy-v1', 1.9)`,
			},
			{
				name: "body fat above range",
				sql: `INSERT INTO tape_measurements (
						week_start, measured_on, neck_cm, waist_cm,
						formula_sex, height_cm_used, formula_version, body_fat_pct
					) VALUES ('2027-01-04', '2027-01-05', 38, 90, 'm', 175, 'navy-v1', 80.1)`,
			},
		}

		for i, tc := range badInserts {
			t.Run(tc.name, func(t *testing.T) {
				savepoint := "bad_tape_" + string(rune('a'+i))
				if _, err := tx.Exec(ctx, "SAVEPOINT "+savepoint); err != nil {
					t.Fatalf("savepoint: %v", err)
				}
				if _, err := tx.Exec(ctx, tc.sql); err == nil {
					t.Errorf("%s succeeded, want constraint error", tc.name)
				}
				if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT "+savepoint); err != nil {
					t.Fatalf("rollback to savepoint: %v", err)
				}
			})
		}
	})

	t.Run("down drops tape table", func(t *testing.T) {
		pool := testPool(t)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tx := beginTempMigration(t, pool, ctx)
		defer func() { _ = tx.Rollback(ctx) }()
		runMigrationStatements(t, tx, ctx, up)
		runMigrationStatements(t, tx, ctx, down)

		var table *string
		if err := tx.QueryRow(ctx, "SELECT to_regclass('tape_measurements')").Scan(&table); err != nil {
			t.Fatalf("lookup table after down: %v", err)
		}
		if table != nil {
			t.Fatalf("table after down = %q, want dropped", *table)
		}
	})
}

func migration005Statements(t *testing.T) (up, down []string) {
	t.Helper()
	raw, err := os.ReadFile("../../sql/schema/005_tape_measurements.sql")
	if err != nil {
		t.Fatalf("read migration 005: %v", err)
	}
	_, afterUp, ok := strings.Cut(string(raw), "-- +goose Up")
	if !ok {
		t.Fatal("migration 005 has no Up section")
	}
	upSection, downSection, ok := strings.Cut(afterUp, "-- +goose Down")
	if !ok {
		t.Fatal("migration 005 has no Down section")
	}
	up = splitMigrationSQL(t, upSection)
	down = splitMigrationSQL(t, downSection)
	if len(up) == 0 || len(down) == 0 {
		t.Fatalf("migration 005 statements = %d up / %d down, want both", len(up), len(down))
	}
	return up, down
}

func splitMigrationSQL(t *testing.T, section string) []string {
	t.Helper()
	var statements []string
	for _, part := range strings.Split(section, ";") {
		var lines []string
		for _, line := range strings.Split(part, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "--") {
				continue
			}
			lines = append(lines, line)
		}
		if stmt := strings.TrimSpace(strings.Join(lines, "\n")); stmt != "" {
			statements = append(statements, stmt)
		}
	}
	return statements
}
