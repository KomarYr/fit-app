package body

import (
	"testing"
	"time"
)

func snapAt(t time.Time, weight float64) Snapshot {
	return Snapshot{TakenAt: t, WeightKg: weight}
}

func TestScoreRangeBands(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	profile := Profile{HeightCm: 200} // BMI = weight / 4

	tests := []struct {
		name   string
		weight float64
		want   int
	}{
		{name: "below 15", weight: 56, want: 0},
		{name: "at 15", weight: 60, want: 0},
		{name: "between 15 and 18.5", weight: 67, want: 25},
		{name: "at 18.5", weight: 74, want: 50},
		{name: "in plateau", weight: 84, want: 50},
		{name: "at 24.9", weight: 99.6, want: 50},
		{name: "between 24.9 and 30", weight: 108, want: 40},
		{name: "at 30", weight: 120, want: 25},
		{name: "between 30 and 35", weight: 130, want: 18},
		{name: "at 35", weight: 140, want: 10},
		{name: "between 35 and 40", weight: 150, want: 5},
		{name: "at 40", weight: 160, want: 0},
		{name: "above 40", weight: 180, want: 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Score(profile, []Snapshot{snapAt(now, tc.weight)}, now)
			if got.Parts.Range != tc.want {
				t.Errorf("Range = %d, want %d", got.Parts.Range, tc.want)
			}
		})
	}

	if got := Score(profile, nil, now); got.Parts.Range != 0 {
		t.Errorf("Range with no snapshots = %d, want 0", got.Parts.Range)
	}
	if got := Score(Profile{}, []Snapshot{snapAt(now, 84)}, now); got.Parts.Range != 0 {
		t.Errorf("Range with invalid height = %d, want 0", got.Parts.Range)
	}
	if got := Score(profile, []Snapshot{snapAt(now, 0)}, now); got.Parts.Range != 0 {
		t.Errorf("Range with zero weight = %d, want 0", got.Parts.Range)
	}
}

func TestScoreTrendBands(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	// Three readings at 2-week spacing; slope in kg/week is the weight delta.
	trendSnaps := func(slopePerWeek float64) []Snapshot {
		return []Snapshot{
			snapAt(now.Add(-28*scoreDay), 80),
			snapAt(now.Add(-14*scoreDay), 80+slopePerWeek*2),
			snapAt(now, 80+slopePerWeek*4),
		}
	}

	tests := []struct {
		name       string
		direction  string
		slope      float64
		want       int
		wantSparse bool
	}{
		{name: "lose fast", direction: "lose", slope: -0.75, want: 30},
		{name: "lose boundary", direction: "lose", slope: -0.25, want: 30},
		{name: "lose half band", direction: "lose", slope: -0.125, want: 23},
		{name: "lose flat", direction: "lose", slope: 0, want: 15},
		{name: "lose gaining", direction: "lose", slope: 0.25, want: 0},
		{name: "gain fast", direction: "gain", slope: 0.5, want: 30},
		{name: "gain flat", direction: "gain", slope: 0, want: 15},
		{name: "gain losing", direction: "gain", slope: -0.25, want: 0},
		{name: "maintain flat", direction: "maintain", slope: 0, want: 30},
		{name: "maintain small", direction: "maintain", slope: 0.05, want: 30},
		{name: "maintain mid", direction: "maintain", slope: 0.3, want: 15},
		{name: "maintain large", direction: "maintain", slope: 0.5, want: 0},
		{name: "unknown is maintain", direction: "", slope: 0.3, want: 15},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			profile := Profile{HeightCm: 200, GoalDirection: tc.direction}
			got := Score(profile, trendSnaps(tc.slope), now)
			if got.Parts.Trend != tc.want {
				t.Errorf("Trend = %d, want %d", got.Parts.Trend, tc.want)
			}
			if got.Parts.TrendSparse != tc.wantSparse {
				t.Errorf("TrendSparse = %v, want %v", got.Parts.TrendSparse, tc.wantSparse)
			}
		})
	}
}

func TestScoreTrendSparse(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	profile := Profile{HeightCm: 200, GoalDirection: "lose"}

	two := []Snapshot{
		snapAt(now.Add(-7*scoreDay), 80),
		snapAt(now, 79),
	}
	got := Score(profile, two, now)
	if got.Parts.Trend != 15 || !got.Parts.TrendSparse {
		t.Errorf("two readings: Trend=%d sparse=%v, want 15/true", got.Parts.Trend, got.Parts.TrendSparse)
	}

	sameTime := []Snapshot{
		snapAt(now, 80),
		snapAt(now, 79.8),
		snapAt(now, 79.6),
	}
	got = Score(profile, sameTime, now)
	if got.Parts.Trend != 15 || !got.Parts.TrendSparse {
		t.Errorf("same timestamp: Trend=%d sparse=%v, want 15/true", got.Parts.Trend, got.Parts.TrendSparse)
	}

	three := []Snapshot{
		snapAt(now.Add(-21*scoreDay), 80),
		snapAt(now.Add(-14*scoreDay), 79.8),
		snapAt(now.Add(-7*scoreDay), 79.6),
	}
	got = Score(profile, three, now)
	if got.Parts.TrendSparse {
		t.Error("three readings: TrendSparse = true, want false")
	}
}

func TestScoreTrendWindow(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	profile := Profile{HeightCm: 200, GoalDirection: "lose"}

	// A reading one hour before the 28-day boundary must not be used.
	snaps := []Snapshot{
		snapAt(now.Add(-trendWindow-time.Hour), 100),
		snapAt(now.Add(-21*scoreDay), 80),
		snapAt(now.Add(-14*scoreDay), 79.5),
		snapAt(now, 79),
	}
	got := Score(profile, snaps, now)
	if got.Parts.Trend != 30 || got.Parts.TrendSparse {
		t.Errorf("Trend = %d sparse=%v, want 30/false", got.Parts.Trend, got.Parts.TrendSparse)
	}

	// Exactly at the 28-day boundary is included.
	snaps[0].TakenAt = now.Add(-trendWindow)
	got = Score(profile, snaps, now)
	if got.Parts.TrendSparse {
		t.Error("boundary reading was excluded from trend window")
	}
}

func TestScoreConsistency(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	profile := Profile{HeightCm: 200}

	for _, tc := range []struct {
		name  string
		count int
		want  int
	}{
		{name: "none", count: 0, want: 0},
		{name: "one", count: 1, want: 5},
		{name: "two", count: 2, want: 10},
		{name: "three", count: 3, want: 10},
		{name: "four", count: 4, want: 20},
		{name: "five", count: 5, want: 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snaps := make([]Snapshot, 0, tc.count)
			for i := 0; i < tc.count; i++ {
				snaps = append(snaps, snapAt(now.Add(-time.Duration(i)*scoreDay), 80))
			}
			got := Score(profile, snaps, now)
			if got.Parts.Consistency != tc.want {
				t.Errorf("Consistency = %d, want %d", got.Parts.Consistency, tc.want)
			}
		})
	}

	// 14-day boundary is included; older and future readings are excluded.
	snaps := []Snapshot{
		snapAt(now.Add(-consistencyWindow), 80),
		snapAt(now.Add(-consistencyWindow-time.Nanosecond), 80),
		snapAt(now.Add(time.Second), 80),
	}
	got := Score(profile, snaps, now)
	if got.Parts.Consistency != 5 {
		t.Errorf("Consistency with boundary/future = %d, want 5", got.Parts.Consistency)
	}
}

func TestScoreBoundariesAndInputOrder(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	profile := Profile{HeightCm: 200, GoalDirection: "lose"}
	snaps := []Snapshot{
		{TakenAt: now.Add(-21 * scoreDay), WeightKg: 82, ID: 1},
		{TakenAt: now.Add(-14 * scoreDay), WeightKg: 81, ID: 2},
		{TakenAt: now, WeightKg: 80, ID: 3},
		{TakenAt: now.Add(time.Second), WeightKg: 60, ID: 4}, // future: ignored
	}
	original := append([]Snapshot(nil), snaps...)

	got := Score(profile, snaps, now)
	if got.Total != got.Parts.Range+got.Parts.Trend+got.Parts.Consistency {
		t.Errorf("Total = %d, parts sum = %d", got.Total, got.Parts.Range+got.Parts.Trend+got.Parts.Consistency)
	}
	for i := range snaps {
		if snaps[i] != original[i] {
			t.Fatalf("Score mutated input at %d: got %+v, want %+v", i, snaps[i], original[i])
		}
	}

	reversed := []Snapshot{snaps[3], snaps[2], snaps[1], snaps[0]}
	if gotRev := Score(profile, reversed, now); gotRev != got {
		t.Errorf("Score depends on input order: got %+v, reversed %+v", got, gotRev)
	}
}
