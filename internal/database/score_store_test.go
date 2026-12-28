package database

import (
	"context"
	"testing"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
)

func TestStoreSnapshotScoreRoundTrip(t *testing.T) {
	pool := testPool(t)
	store := New(pool)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := pool.Exec(ctx, "DELETE FROM snapshots"); err != nil {
		t.Fatalf("clear snapshots: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM snapshots"); err != nil {
			t.Errorf("cleanup snapshots: %v", err)
		}
	})

	wantScore := body.ScoreResult{
		Total: 77,
		Parts: body.ScoreParts{
			Range:       50,
			Trend:       15,
			Consistency: 12,
			TrendSparse: true,
		},
	}
	t0 := time.Date(2026, time.December, 22, 12, 0, 0, 0, time.UTC)
	saved, err := store.Save(ctx, body.Snapshot{
		TakenAt:  t0,
		WeightKg: 84.3,
		Score:    &wantScore,
	})
	if err != nil {
		t.Fatalf("Save(scored) error = %v", err)
	}
	if saved.Score == nil {
		t.Fatal("Save(scored) Score = nil, want stored score")
	}
	if *saved.Score != wantScore {
		t.Errorf("Save(scored) Score = %+v, want %+v", *saved.Score, wantScore)
	}

	manual, err := store.Save(ctx, body.Snapshot{
		TakenAt:  t0.Add(time.Hour),
		WeightKg: 83.9,
	})
	if err != nil {
		t.Fatalf("Save(manual) error = %v", err)
	}
	if manual.Score != nil {
		t.Errorf("Save(manual) Score = %+v, want nil", *manual.Score)
	}

	history, err := store.Snapshots(ctx, 2)
	if err != nil {
		t.Fatalf("Snapshots() error = %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("len(Snapshots) = %d, want 2", len(history))
	}
	if history[0].ID != manual.ID || history[0].Score != nil {
		t.Errorf("manual history row = id %d score %+v, want id %d nil score", history[0].ID, history[0].Score, manual.ID)
	}
	if history[1].ID != saved.ID || history[1].Score == nil || *history[1].Score != wantScore {
		t.Errorf("scored history row = id %d score %+v, want id %d %+v", history[1].ID, history[1].Score, saved.ID, wantScore)
	}

	bad := body.ScoreResult{Total: 101, Parts: body.ScoreParts{Range: 50, Trend: 30, Consistency: 21}}
	if _, err := store.Save(ctx, body.Snapshot{TakenAt: t0, WeightKg: 80, Score: &bad}); err == nil {
		t.Fatal("Save(score 101) error = nil, want out-of-range error")
	}
	mismatch := body.ScoreResult{Total: 80, Parts: body.ScoreParts{Range: 50, Trend: 15, Consistency: 10}}
	if _, err := store.Save(ctx, body.Snapshot{TakenAt: t0, WeightKg: 80, Score: &mismatch}); err == nil {
		t.Fatal("Save(total != parts sum) error = nil, want mismatch error")
	}
}

func TestStoreRejectsOneSidedScorePair(t *testing.T) {
	pool := testPool(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tests := []struct {
		name string
		sql  string
	}{
		{
			name: "score without parts",
			sql:  "INSERT INTO snapshots (taken_at, week_start, weight_kg, score) VALUES (now(), '2026-12-21', 70, 50)",
		},
		{
			name: "parts without score",
			sql:  "INSERT INTO snapshots (taken_at, week_start, weight_kg, score_parts) VALUES (now(), '2026-12-21', 70, '{\"range\":10}'::jsonb)",
		},
		{
			name: "score over 100",
			sql:  "INSERT INTO snapshots (taken_at, week_start, weight_kg, score, score_parts) VALUES (now(), '2026-12-21', 70, 101, '{}'::jsonb)",
		},
		{
			name: "parts not an object",
			sql:  "INSERT INTO snapshots (taken_at, week_start, weight_kg, score, score_parts) VALUES (now(), '2026-12-21', 70, 50, '[]'::jsonb)",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := pool.Exec(ctx, tc.sql); err == nil {
				t.Fatal("INSERT error = nil, want constraint failure")
			}
		})
	}
}
