package web

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
)

func TestDashboardEmpty(t *testing.T) {
	store := &fakeStore{}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/html; charset=utf-8", ct)
	}
	page := rec.Body.String()
	for _, want := range []string{
		"<title>Dashboard - Body Composition</title>",
		"No profile set up yet.",
		`href="/settings"`,
		"No snapshots saved yet.",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q", want)
		}
	}
	if store.snapshotsCalls != 1 {
		t.Fatalf("Snapshots called %d times, want 1", store.snapshotsCalls)
	}
	if store.lastLimit != recentLimit {
		t.Fatalf("Snapshots limit = %d, want %d", store.lastLimit, recentLimit)
	}
	if store.profileCalls != 1 {
		t.Fatalf("Profile called %d times, want 1", store.profileCalls)
	}
}

func TestDashboardShowsLatestAndHistory(t *testing.T) {
	composition := body.BodyComposition{
		BMI:          27.5,
		FatPercent:   28,
		WaterPercent: 51.2,
		MuscleMass:   61.23,
		BoneMass:     3.45,
		VisceralFat:  8.5,
		BMR:          1789,
		MetabolicAge: 40,
		BodyTypeName: "overweight",
	}
	store := &fakeStore{
		profile: body.Profile{
			Sex:       body.Male,
			BirthDate: time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
			HeightCm:  175,
		},
		snapshots: []body.Snapshot{
			{
				ID:             2,
				TakenAt:        time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC),
				WeightKg:       84.3,
				Composition:    &composition,
				FormulaVersion: body.FormulaVersion,
			},
			{
				ID:       1,
				TakenAt:  time.Date(2026, time.December, 17, 9, 30, 0, 0, time.UTC),
				WeightKg: 83.9,
			},
		},
	}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	page := rec.Body.String()
	for _, want := range []string{
		"Latest snapshot",
		"2026-12-18 12:00 UTC",
		"84.3",
		"Body fat (estimate)",
		"28.0%",
		"51.2%",
		"61.23 kg",
		"3.45 kg",
		"1789 kcal/day",
		"40 years",
		"overweight",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q", want)
		}
	}
	if !strings.Contains(page, body.FormulaVersion) {
		t.Errorf("page missing formula version %q", body.FormulaVersion)
	}
	if !strings.Contains(page, "2026-12-17 09:30") {
		t.Error("page missing older snapshot row")
	}
	if !strings.Contains(page, "no estimate") {
		t.Error("page missing no-estimate history row")
	}
	if strings.Contains(page, "No profile set up yet.") {
		t.Error("page shows setup warning for an existing profile")
	}
}

func TestDashboardSnapshotsFailure(t *testing.T) {
	store := &fakeStore{snapshotsErr: errors.New("snapshot query exploded")}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if strings.Contains(rec.Body.String(), "snapshot query exploded") {
		t.Fatalf("response leaks store error: %q", rec.Body.String())
	}
	if store.profileCalls != 0 {
		t.Fatalf("Profile called %d times after snapshots failed, want 0", store.profileCalls)
	}
}

func TestDashboardProfileFailure(t *testing.T) {
	store := &fakeStore{profileErr: errors.New("profile query exploded")}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if strings.Contains(rec.Body.String(), "profile query exploded") {
		t.Fatalf("response leaks store error: %q", rec.Body.String())
	}
}

func TestDashboardShowsStoredScore(t *testing.T) {
	score := body.ScoreResult{
		Total: 85,
		Parts: body.ScoreParts{Range: 50, Trend: 20, Consistency: 15},
	}
	store := &fakeStore{
		profile: body.Profile{Sex: body.Male, HeightCm: 175},
		snapshots: []body.Snapshot{
			{TakenAt: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), WeightKg: 84.3, Score: &score},
		},
	}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	page := rec.Body.String()
	for _, want := range []string{
		"85",
		"on track",
		"Range: 50",
		"Trend: 20",
		"Consistency: 15",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q", want)
		}
	}
}

func TestDashboardScoreBands(t *testing.T) {
	tests := []struct {
		total int
		want  string
	}{
		{total: 80, want: "on track"},
		{total: 79, want: "steady"},
		{total: 60, want: "steady"},
		{total: 59, want: "drifting"},
		{total: 40, want: "drifting"},
		{total: 39, want: "needs attention"},
	}
	for _, tc := range tests {
		t.Run(tc.want, func(t *testing.T) {
			score := body.ScoreResult{Total: tc.total, Parts: body.ScoreParts{Range: 50, Trend: 20, Consistency: 10}}
			store := &fakeStore{
				profile: body.Profile{Sex: body.Male, HeightCm: 175},
				snapshots: []body.Snapshot{
					{TakenAt: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), WeightKg: 84.3, Score: &score},
				},
			}
			page := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "").Body.String()
			if !strings.Contains(page, tc.want) {
				t.Errorf("page missing band %q", tc.want)
			}
		})
	}
}

func TestDashboardShowsSparseTrend(t *testing.T) {
	score := body.ScoreResult{
		Total: 60,
		Parts: body.ScoreParts{Range: 40, Trend: 15, Consistency: 5, TrendSparse: true},
	}
	store := &fakeStore{
		profile: body.Profile{Sex: body.Male, HeightCm: 175},
		snapshots: []body.Snapshot{
			{TakenAt: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), WeightKg: 84.3, Score: &score},
		},
	}
	page := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "").Body.String()
	for _, want := range []string{"60", "not enough data", "Range: 40", "Trend: 15", "Consistency: 5"} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q", want)
		}
	}
}

func TestDashboardScoreUnavailable(t *testing.T) {
	composition := body.BodyComposition{BMI: 27.5, FatPercent: 28}
	tests := []struct {
		name string
		snap body.Snapshot
	}{
		{
			name: "nil score and nil composition",
			snap: body.Snapshot{TakenAt: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), WeightKg: 84.3},
		},
		{
			name: "nil score with composition",
			snap: body.Snapshot{
				TakenAt:        time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC),
				WeightKg:       84.3,
				Composition:    &composition,
				FormulaVersion: body.FormulaVersion,
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{
				profile:   body.Profile{Sex: body.Male, HeightCm: 175},
				snapshots: []body.Snapshot{tc.snap},
			}
			page := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "").Body.String()
			if !strings.Contains(page, "No score stored for this reading.") {
				t.Error("page missing unavailable-score message")
			}
			if !strings.Contains(page, "<td>—</td>") {
				t.Error("history missing em dash for nil score")
			}
		})
	}
}
