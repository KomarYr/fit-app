package database

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KomarYr/fit-app/internal/body"
)

// testPool skips unless TEST_DATABASE_URL points at a Postgres that has been
// migrated. Keeping the check env-based means the normal `go test ./...` gate
// needs no database; CI is where this runs.
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set; needs a migrated Postgres")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestStoreSave(t *testing.T) {
	pool := testPool(t)
	store := New(pool)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	want := body.Snapshot{
		TakenAt:         time.Now().UTC().Truncate(time.Microsecond),
		WeightKg:        84.3,
		ImpedanceOhm:    512.4,
		ImpedanceLowOhm: 498.1,
		ScaleProfileID:  1,
		Note:            "after breakfast",
	}
	composition, err := body.Compute(want.WeightKg, want.ImpedanceOhm, body.UserProfile{
		Sex:      body.Male,
		AgeYears: 36,
		HeightCm: 175,
	})
	if err != nil {
		t.Fatalf("Compute() error = %v", err)
	}
	want.Composition = &composition
	want.FormulaVersion = body.FormulaVersion

	got, err := store.Save(ctx, want)
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM snapshots WHERE id = $1", got.ID); err != nil {
			t.Errorf("cleanup snapshot: %v", err)
		}
	})

	if got.ID <= 0 {
		t.Fatalf("Save() id = %d, want > 0", got.ID)
	}
	if !got.TakenAt.Equal(want.TakenAt) {
		t.Errorf("TakenAt = %v, want %v", got.TakenAt, want.TakenAt)
	}
	if got.WeightKg != want.WeightKg {
		t.Errorf("WeightKg = %v, want %v", got.WeightKg, want.WeightKg)
	}
	if got.ImpedanceOhm != want.ImpedanceOhm {
		t.Errorf("ImpedanceOhm = %v, want %v", got.ImpedanceOhm, want.ImpedanceOhm)
	}
	if got.ImpedanceLowOhm != want.ImpedanceLowOhm {
		t.Errorf("ImpedanceLowOhm = %v, want %v", got.ImpedanceLowOhm, want.ImpedanceLowOhm)
	}
	if got.ScaleProfileID != want.ScaleProfileID {
		t.Errorf("ScaleProfileID = %d, want %d", got.ScaleProfileID, want.ScaleProfileID)
	}
	if got.Composition == nil {
		t.Fatal("Composition = nil, want an estimate")
	}
	if *got.Composition != composition {
		t.Errorf("Composition = %+v, want %+v", *got.Composition, composition)
	}
	if got.FormulaVersion != want.FormulaVersion {
		t.Errorf("FormulaVersion = %q, want %q", got.FormulaVersion, want.FormulaVersion)
	}
	if got.Note != want.Note {
		t.Errorf("Note = %q, want %q", got.Note, want.Note)
	}
}

// TestStoreSaveManual covers the other shape: no impedance, no scale slot, no
// composition. The nullable columns must come back as the domain's zero
// values, not as a scan failure.
func TestStoreSaveManual(t *testing.T) {
	pool := testPool(t)
	store := New(pool)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	want := body.Snapshot{
		TakenAt:  time.Now().UTC().Truncate(time.Microsecond),
		WeightKg: 70.2,
		Note:     "manual entry",
	}

	got, err := store.Save(ctx, want)
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM snapshots WHERE id = $1", got.ID); err != nil {
			t.Errorf("cleanup snapshot: %v", err)
		}
	})

	if got.ImpedanceOhm != 0 || got.ImpedanceLowOhm != 0 || got.ScaleProfileID != 0 {
		t.Errorf("optional measurement fields = %+v, want zero values", got)
	}
	if got.Composition != nil || got.FormulaVersion != "" {
		t.Errorf("composition = %+v, version = %q, want absent", got.Composition, got.FormulaVersion)
	}
}

// TestStoreSaveRejectsMismatchedComposition catches the half-written case
// before it reaches the CHECK: an estimate without provenance, or provenance
// without an estimate, is not a row.
func TestStoreSaveRejectsMismatchedComposition(t *testing.T) {
	pool := testPool(t)
	store := New(pool)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	composition := body.BodyComposition{BMI: 24.5}
	cases := []struct {
		name string
		snap body.Snapshot
	}{
		{
			name: "estimate without a version",
			snap: body.Snapshot{
				TakenAt:     time.Now().UTC(),
				WeightKg:    70,
				Composition: &composition,
			},
		},
		{
			name: "version without an estimate",
			snap: body.Snapshot{
				TakenAt:        time.Now().UTC(),
				WeightKg:       70,
				FormulaVersion: body.FormulaVersion,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := store.Save(ctx, tc.snap); err == nil {
				t.Fatal("Save() error = nil, want composition/version mismatch")
			}
		})
	}
}

// TestStoreSaveRejectsBadScaleProfile proves the CHECK constraint is the
// backstop, not a comment: the scale has eight slots, so nine is not a row.
func TestStoreSaveRejectsBadScaleProfile(t *testing.T) {
	pool := testPool(t)
	store := New(pool)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := store.Save(ctx, body.Snapshot{
		TakenAt:        time.Now().UTC(),
		WeightKg:       70,
		ScaleProfileID: 9,
	})
	if err == nil {
		t.Fatal("Save() error = nil, want check-constraint error")
	}
}

// TestProfileIsSingleton proves the profile table holds one row. The app
// inserts without an id and reads row 1; a second default insert or an
// explicit id=2 would make “which profile?” ambiguous.
func TestProfileIsSingleton(t *testing.T) {
	pool := testPool(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := pool.Exec(ctx, `
        INSERT INTO profile (sex, birth_date, height_cm)
        VALUES ('m', '1990-01-01', 175)`); err != nil {
		t.Fatalf("insert the default profile: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM profile WHERE id = 1"); err != nil {
			t.Errorf("cleanup profile: %v", err)
		}
	})

	if _, err := pool.Exec(ctx, `
        INSERT INTO profile (sex, birth_date, height_cm)
        VALUES ('f', '1992-02-02', 165)`); err == nil {
		t.Fatal("second default profile insert succeeded, want a primary-key error")
	}

	if _, err := pool.Exec(ctx, `
        INSERT INTO profile (id, sex, birth_date, height_cm)
        VALUES (2, 'm', '1990-01-01', 175)`); err == nil {
		t.Fatal("insert profile id=2 succeeded, want singleton check to reject it")
	}
}
