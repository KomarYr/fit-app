package database

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestStoreProfileTimezoneRoundTrip(t *testing.T) {
	pool := testPool(t)
	store := New(pool)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := pool.Exec(ctx, "DELETE FROM profile"); err != nil {
		t.Fatalf("clear profile: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM profile"); err != nil {
			t.Errorf("cleanup profile: %v", err)
		}
	})

	base := body.Profile{
		Sex:           body.Male,
		BirthDate:     time.Date(1990, time.January, 2, 0, 0, 0, 0, time.UTC),
		HeightCm:      175,
		GoalDirection: "maintain",
	}
	for _, tc := range []struct {
		name     string
		timezone string
		want     string
	}{
		{name: "named zone", timezone: "America/New_York", want: "America/New_York"},
		{name: "empty defaults to utc", timezone: "", want: "UTC"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := base
			profile.Timezone = tc.timezone
			if err := store.SaveProfile(ctx, profile); err != nil {
				t.Fatalf("SaveProfile() error = %v", err)
			}
			got, err := store.Profile(ctx)
			if err != nil {
				t.Fatalf("Profile() error = %v", err)
			}
			if got.Timezone != tc.want {
				t.Fatalf("Timezone = %q, want %q", got.Timezone, tc.want)
			}
		})
	}

	bad := base
	bad.Timezone = "Mars/Olympus"
	if err := store.SaveProfile(ctx, bad); !errors.Is(err, body.ErrInvalidTimezone) {
		t.Fatalf("SaveProfile(invalid timezone) error = %v, want ErrInvalidTimezone", err)
	}
}

func TestStoreSnapshotWeekStartRoundTripAndConstraints(t *testing.T) {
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

	takenAt := time.Date(2026, time.December, 23, 12, 0, 0, 0, time.UTC)
	weekStart := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	saved, err := store.Save(ctx, body.Snapshot{
		TakenAt:   takenAt,
		WeekStart: weekStart,
		WeightKg:  84.3,
	})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if got := saved.WeekStart.Format("2006-01-02"); got != "2026-12-21" {
		t.Errorf("saved WeekStart = %s, want 2026-12-21", got)
	}

	fallback, err := store.Save(ctx, body.Snapshot{
		TakenAt:  time.Date(2026, time.December, 27, 23, 0, 0, 0, time.UTC),
		WeightKg: 84.0,
	})
	if err != nil {
		t.Fatalf("Save(no WeekStart) error = %v", err)
	}
	if got := fallback.WeekStart.Format("2006-01-02"); got != "2026-12-21" {
		t.Errorf("fallback WeekStart = %s, want 2026-12-21", got)
	}

	if _, err := store.Save(ctx, body.Snapshot{
		TakenAt:   takenAt,
		WeekStart: time.Date(2026, time.December, 22, 0, 0, 0, 0, time.UTC),
		WeightKg:  83.5,
	}); !errors.Is(err, body.ErrInvalidWeekStart) {
		t.Fatalf("Save(Tuesday WeekStart) error = %v, want ErrInvalidWeekStart", err)
	}

	history, err := store.Snapshots(ctx, 10)
	if err != nil {
		t.Fatalf("Snapshots() error = %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("len(Snapshots) = %d, want 2", len(history))
	}
	for _, snap := range history {
		if got := snap.WeekStart.Format("2006-01-02"); got != "2026-12-21" {
			t.Errorf("history row %d WeekStart = %s, want 2026-12-21", snap.ID, got)
		}
	}

	// Updating the profile timezone later must not move stored week keys.
	if _, err := pool.Exec(ctx, `
		INSERT INTO profile (id, sex, birth_date, height_cm, goal_direction, timezone)
		VALUES (1, 'm', '1990-01-01', 175, 'maintain', 'America/New_York')
		ON CONFLICT (id) DO UPDATE SET timezone = EXCLUDED.timezone`); err != nil {
		t.Fatalf("set profile timezone: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM profile"); err != nil {
			t.Errorf("cleanup profile: %v", err)
		}
	})
	if _, err := pool.Exec(ctx, "UPDATE profile SET timezone = 'Asia/Tokyo' WHERE id = 1"); err != nil {
		t.Fatalf("change profile timezone: %v", err)
	}
	history, err = store.Snapshots(ctx, 10)
	if err != nil {
		t.Fatalf("Snapshots() after timezone change error = %v", err)
	}
	for _, snap := range history {
		if got := snap.WeekStart.Format("2006-01-02"); got != "2026-12-21" {
			t.Errorf("row %d WeekStart moved to %s after timezone change", snap.ID, got)
		}
	}

	if _, err := pool.Exec(ctx,
		"INSERT INTO snapshots (taken_at, weight_kg) VALUES (now(), 80)"); err == nil {
		t.Fatal("raw INSERT without week_start succeeded, want NOT NULL error")
	}
	if _, err := pool.Exec(ctx,
		"INSERT INTO snapshots (taken_at, week_start, weight_kg) VALUES (now(), '2026-12-22', 80)"); err == nil {
		t.Fatal("raw INSERT with Tuesday week_start succeeded, want Monday CHECK error")
	}
}

func TestMigration004Backfill(t *testing.T) {
	statements := migration004UpStatements(t)

	t.Run("existing profile defaults UTC and backfills rows", func(t *testing.T) {
		pool := testPool(t)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tx := beginTempMigration(t, pool, ctx)
		defer func() { _ = tx.Rollback(ctx) }()

		if _, err := tx.Exec(ctx, "CREATE TEMP TABLE profile (id smallint PRIMARY KEY) ON COMMIT DROP"); err != nil {
			t.Fatalf("create old profile: %v", err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO profile (id) VALUES (1)"); err != nil {
			t.Fatalf("insert old profile: %v", err)
		}
		createOldSnapshotsTable(t, tx, ctx)
		insertBackfillRows(t, tx, ctx, map[string]string{
			"2026-12-20T23:30:00Z": "2026-12-14",
			"2026-12-21T00:00:00Z": "2026-12-21",
			"2026-12-27T23:59:59Z": "2026-12-21",
			"2026-12-28T00:00:00Z": "2026-12-28",
		})

		runMigrationStatements(t, tx, ctx, statements)

		var timezone string
		if err := tx.QueryRow(ctx, "SELECT timezone FROM profile WHERE id = 1").Scan(&timezone); err != nil {
			t.Fatalf("read profile timezone: %v", err)
		}
		if timezone != "UTC" {
			t.Fatalf("profile timezone = %q, want UTC default", timezone)
		}
		assertBackfilledWeeks(t, tx, ctx, map[string]string{
			"2026-12-20T23:30:00Z": "2026-12-14",
			"2026-12-21T00:00:00Z": "2026-12-21",
			"2026-12-27T23:59:59Z": "2026-12-21",
			"2026-12-28T00:00:00Z": "2026-12-28",
		})
		assertWeekConstraints(t, tx, ctx)
	})

	t.Run("no profile falls back to UTC", func(t *testing.T) {
		pool := testPool(t)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tx := beginTempMigration(t, pool, ctx)
		defer func() { _ = tx.Rollback(ctx) }()

		if _, err := tx.Exec(ctx, "CREATE TEMP TABLE profile (id smallint PRIMARY KEY) ON COMMIT DROP"); err != nil {
			t.Fatalf("create old profile: %v", err)
		}
		createOldSnapshotsTable(t, tx, ctx)
		insertBackfillRows(t, tx, ctx, map[string]string{
			"2026-12-27T23:30:00Z": "2026-12-21",
			"2026-12-28T00:30:00Z": "2026-12-28",
		})

		runMigrationStatements(t, tx, ctx, statements)

		assertBackfilledWeeks(t, tx, ctx, map[string]string{
			"2026-12-27T23:30:00Z": "2026-12-21",
			"2026-12-28T00:30:00Z": "2026-12-28",
		})
	})

	t.Run("profile timezone drives local week across midnight and DST", func(t *testing.T) {
		pool := testPool(t)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tx := beginTempMigration(t, pool, ctx)
		defer func() { _ = tx.Rollback(ctx) }()

		if _, err := tx.Exec(ctx, `
			CREATE TEMP TABLE profile (
				id smallint PRIMARY KEY,
				timezone text NOT NULL DEFAULT 'UTC'
			) ON COMMIT DROP`); err != nil {
			t.Fatalf("create profile with timezone: %v", err)
		}
		if _, err := tx.Exec(ctx,
			"INSERT INTO profile (id, timezone) VALUES (1, 'America/New_York')"); err != nil {
			t.Fatalf("insert profile: %v", err)
		}
		createOldSnapshotsTable(t, tx, ctx)
		cases := map[string]string{
			"2026-12-28T03:30:00Z": "2026-12-21", // Sunday 22:30 EST
			"2026-12-28T05:30:00Z": "2026-12-28", // Monday 00:30 EST
			"2026-03-09T03:30:00Z": "2026-03-02", // Sunday 23:30 EDT after spring forward
			"2026-03-09T04:30:00Z": "2026-03-09", // Monday 00:30 EDT
			"2026-11-02T04:30:00Z": "2026-10-26", // Sunday 23:30 EST after fall back
			"2026-11-02T05:30:00Z": "2026-11-02", // Monday 00:30 EST
		}
		insertBackfillRows(t, tx, ctx, cases)

		// The migration's first statement adds profile.timezone; this branch
		// already has the column so it runs the remaining statements.
		rest := make([]string, 0, len(statements))
		for _, stmt := range statements {
			if strings.HasPrefix(strings.ToLower(stmt), "alter table profile") {
				continue
			}
			rest = append(rest, stmt)
		}
		runMigrationStatements(t, tx, ctx, rest)

		assertBackfilledWeeks(t, tx, ctx, cases)
		assertWeekConstraints(t, tx, ctx)
	})
}

func beginTempMigration(t *testing.T, pool *pgxpool.Pool, ctx context.Context) pgx.Tx {
	t.Helper()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin temp migration transaction: %v", err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL search_path TO pg_temp"); err != nil {
		t.Fatalf("set temp search path: %v", err)
	}
	return tx
}

func createOldSnapshotsTable(t *testing.T, tx pgx.Tx, ctx context.Context) {
	t.Helper()
	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE snapshots (
			id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
			taken_at timestamptz NOT NULL
		) ON COMMIT DROP`); err != nil {
		t.Fatalf("create old snapshots table: %v", err)
	}
}

func insertBackfillRows(t *testing.T, tx pgx.Tx, ctx context.Context, cases map[string]string) {
	t.Helper()
	for takenAt := range cases {
		at, err := time.Parse(time.RFC3339, takenAt)
		if err != nil {
			t.Fatalf("parse %q: %v", takenAt, err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO snapshots (taken_at) VALUES ($1)", at); err != nil {
			t.Fatalf("insert snapshot %s: %v", takenAt, err)
		}
	}
}

func runMigrationStatements(t *testing.T, tx pgx.Tx, ctx context.Context, statements []string) {
	t.Helper()
	for i, stmt := range statements {
		if _, err := tx.Exec(ctx, stmt); err != nil {
			t.Fatalf("migration statement %d failed: %v\n%s", i, err, stmt)
		}
	}
}

func assertBackfilledWeeks(t *testing.T, tx pgx.Tx, ctx context.Context, cases map[string]string) {
	t.Helper()
	for takenAt, want := range cases {
		at, err := time.Parse(time.RFC3339, takenAt)
		if err != nil {
			t.Fatalf("parse %q: %v", takenAt, err)
		}
		var got time.Time
		if err := tx.QueryRow(ctx,
			"SELECT week_start FROM snapshots WHERE taken_at = $1", at).Scan(&got); err != nil {
			t.Fatalf("read week_start for %s: %v", takenAt, err)
		}
		if formatted := got.Format("2006-01-02"); formatted != want {
			t.Errorf("week_start for %s = %s, want %s", takenAt, formatted, want)
		}
	}
}

func assertWeekConstraints(t *testing.T, tx pgx.Tx, ctx context.Context) {
	t.Helper()
	if _, err := tx.Exec(ctx, "SAVEPOINT missing_week_start"); err != nil {
		t.Fatalf("savepoint: %v", err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO snapshots (taken_at) VALUES (now())"); err == nil {
		t.Error("INSERT without week_start succeeded, want NOT NULL error")
	}
	if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT missing_week_start"); err != nil {
		t.Fatalf("rollback to savepoint: %v", err)
	}
	if _, err := tx.Exec(ctx, "SAVEPOINT tuesday_week_start"); err != nil {
		t.Fatalf("savepoint: %v", err)
	}
	if _, err := tx.Exec(ctx,
		"INSERT INTO snapshots (taken_at, week_start) VALUES (now(), '2026-12-22')"); err == nil {
		t.Error("INSERT with Tuesday week_start succeeded, want Monday CHECK error")
	}
	if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT tuesday_week_start"); err != nil {
		t.Fatalf("rollback to savepoint: %v", err)
	}
}

func migration004UpStatements(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("../../sql/schema/004_weeks_and_timezone.sql")
	if err != nil {
		t.Fatalf("read migration 004: %v", err)
	}
	_, after, ok := strings.Cut(string(raw), "-- +goose Up")
	if !ok {
		t.Fatal("migration 004 has no Up section")
	}
	up, _, _ := strings.Cut(after, "-- +goose Down")
	var upStatements []string
	for _, part := range strings.Split(up, ";") {
		var lines []string
		for _, line := range strings.Split(part, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "--") {
				continue
			}
			lines = append(lines, line)
		}
		if stmt := strings.TrimSpace(strings.Join(lines, "\n")); stmt != "" {
			upStatements = append(upStatements, stmt)
		}
	}
	if len(upStatements) == 0 {
		t.Fatal("migration 004 Up section has no statements")
	}
	return upStatements
}
