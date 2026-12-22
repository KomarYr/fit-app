package database

import (
	"context"
	"testing"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
)

func TestStoreSnapshots(t *testing.T) {
	pool := testPool(t)
	store := New(pool)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// The integration database is disposable; start and end with no rows so
	// ordering and limit assertions only see this test's snapshots.
	if _, err := pool.Exec(ctx, "DELETE FROM snapshots"); err != nil {
		t.Fatalf("clear snapshots: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM snapshots"); err != nil {
			t.Errorf("cleanup snapshots: %v", err)
		}
	})

	composition := body.BodyComposition{BMI: 27.5, FatPercent: 28, BodyTypeName: "overweight"}
	t0 := time.Date(2026, time.December, 17, 12, 0, 0, 0, time.UTC)

	first, err := store.Save(ctx, body.Snapshot{
		TakenAt:         t0,
		WeightKg:        84.3,
		ImpedanceOhm:    512.4,
		ImpedanceLowOhm: 498.1,
		ScaleProfileID:  3,
		Composition:     &composition,
		FormulaVersion:  body.FormulaVersion,
		Note:            "with estimate",
	})
	if err != nil {
		t.Fatalf("Save(first) error = %v", err)
	}
	second, err := store.Save(ctx, body.Snapshot{
		TakenAt:  t0,
		WeightKg: 84.0,
	})
	if err != nil {
		t.Fatalf("Save(second) error = %v", err)
	}
	third, err := store.Save(ctx, body.Snapshot{
		TakenAt:  t0.Add(time.Hour),
		WeightKg: 83.9,
	})
	if err != nil {
		t.Fatalf("Save(third) error = %v", err)
	}

	got, err := store.Snapshots(ctx, 2)
	if err != nil {
		t.Fatalf("Snapshots(limit 2) error = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len(Snapshots(limit 2)) = %d, want 2", len(got))
	}
	if got[0].ID != third.ID || got[1].ID != second.ID {
		t.Fatalf("Snapshots(limit 2) ids = [%d %d], want [%d %d]",
			got[0].ID, got[1].ID, third.ID, second.ID)
	}

	all, err := store.Snapshots(ctx, 10)
	if err != nil {
		t.Fatalf("Snapshots(limit 10) error = %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("len(Snapshots(limit 10)) = %d, want 3", len(all))
	}
	// Same taken_at tie-breaks by id DESC, so second precedes first.
	wantOrder := []int64{third.ID, second.ID, first.ID}
	for i, want := range wantOrder {
		if all[i].ID != want {
			t.Errorf("all[%d].ID = %d, want %d", i, all[i].ID, want)
		}
	}

	stored := all[2]
	if stored.Composition == nil {
		t.Fatal("stored Composition = nil, want an estimate")
	}
	if *stored.Composition != composition {
		t.Errorf("stored Composition = %+v, want %+v", *stored.Composition, composition)
	}
	if stored.FormulaVersion != body.FormulaVersion {
		t.Errorf("stored FormulaVersion = %q, want %q", stored.FormulaVersion, body.FormulaVersion)
	}
	if stored.WeightKg != 84.3 || stored.ImpedanceOhm != 512.4 || stored.ImpedanceLowOhm != 498.1 {
		t.Errorf("stored weight/impedance = %v/%v/%v, want 84.3/512.4/498.1",
			stored.WeightKg, stored.ImpedanceOhm, stored.ImpedanceLowOhm)
	}
	if stored.ScaleProfileID != 3 {
		t.Errorf("stored ScaleProfileID = %d, want 3", stored.ScaleProfileID)
	}
	if stored.Note != "with estimate" {
		t.Errorf("stored Note = %q, want %q", stored.Note, "with estimate")
	}

	manual := all[0]
	if manual.Composition != nil || manual.FormulaVersion != "" {
		t.Errorf("manual composition/version = %v/%q, want nil/empty", manual.Composition, manual.FormulaVersion)
	}
	if manual.ImpedanceOhm != 0 || manual.ImpedanceLowOhm != 0 || manual.ScaleProfileID != 0 {
		t.Errorf("manual optional fields = %+v, want zero values", manual)
	}

	if _, err := store.Snapshots(ctx, 0); err == nil {
		t.Fatal("Snapshots(limit 0) error = nil, want positive-limit error")
	}
}
