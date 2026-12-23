package body

import (
	"math"
	"sort"
	"time"
)

// ScoreResult is the stored progress score for the one snapshot. Total is always
// Parts.Range + Parts.Trend + Parts.Consistency
type ScoreResult struct {
	Total int
	Parts ScoreParts
}

// ScoreParts is the breakdown stored as JSONB in snapshots.score_parts.
// TrendSparse is true when fewer than three weigh-ins (or zero time spread)
// made the trend slope unavailable; the UI then says "not enough data".
type ScoreParts struct {
	Range       int  `json:"range"`
	Trend       int  `json:"trend"`
	Consistency int  `json:"consistency"`
	TrendSparse bool `json:"trend_sparse,omitempty"`
}

const (
	scoreDay          = 24 * time.Hour
	trendWindow       = 28 * scoreDay
	consistencyWindow = 14 * scoreDay
)

// Score computes the 0-100 progress score. It is pure: no store, no clock,
// and recentSnapshots is not modified.
func Score(profile Profile, recentSnapshots []Snapshot, now time.Time) ScoreResult {
	eligible := make([]Snapshot, 0, len(recentSnapshots))
	for _, snap := range recentSnapshots {
		if !snap.TakenAt.After(now) {
			eligible = append(eligible, snap)
		}
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		if !eligible[i].TakenAt.Equal(eligible[j].TakenAt) {
			return eligible[i].TakenAt.Before(eligible[j].TakenAt)
		}
		if eligible[i].ID != eligible[j].ID {
			return eligible[i].ID < eligible[j].ID
		}
		return eligible[i].WeightKg < eligible[j].WeightKg
	})

	rangeRaw := rangePoints(profile, eligible)
	trendRaw, sparse := trendPoints(profile.GoalDirection, eligible, now)
	consistencyRaw := consistencyPoints(eligible, now)

	parts := ScoreParts{
		Range:       int(math.Round(clamp(rangeRaw, 0, 50))),
		Trend:       int(math.Round(clamp(trendRaw, 0, 30))),
		Consistency: int(math.Round(clamp(consistencyRaw, 0, 20))),
		TrendSparse: sparse,
	}
	return ScoreResult{
		Total: parts.Range + parts.Trend + parts.Consistency,
		Parts: parts,
	}
}

var bmiBreakpoints = [][2]float64{
	{15, 0},
	{18.5, 50},
	{24.9, 50},
	{30, 25},
	{35, 10},
	{40, 0},
}

func rangePoints(profile Profile, eligible []Snapshot) float64 {
	if profile.HeightCm <= 0 || len(eligible) == 0 {
		return 0
	}
	latest := eligible[len(eligible)-1]
	if latest.WeightKg <= 0 || math.IsNaN(latest.WeightKg) || math.IsInf(latest.WeightKg, 0) {
		return 0
	}
	heightM := float64(profile.HeightCm) / 100
	bmi := latest.WeightKg / (heightM * heightM)
	if math.IsNaN(bmi) || math.IsInf(bmi, 0) {
		return 0
	}
	return bmiPoints(bmi)
}

func bmiPoints(bmi float64) float64 {
	if bmi <= bmiBreakpoints[0][0] {
		return bmiBreakpoints[0][1]
	}
	for i := 1; i < len(bmiBreakpoints); i++ {
		x0, y0 := bmiBreakpoints[i-1][0], bmiBreakpoints[i-1][1]
		x1, y1 := bmiBreakpoints[i][0], bmiBreakpoints[i][1]
		if bmi <= x1 {
			if x1 == x0 {
				return y1
			}
			return y0 + (bmi-x0)*(y1-y0)/(x1-x0)
		}
	}
	return bmiBreakpoints[len(bmiBreakpoints)-1][1]
}

func trendPoints(direction string, eligible []Snapshot, now time.Time) (float64, bool) {
	start := now.Add(-trendWindow)
	window := make([]Snapshot, 0, len(eligible))
	for _, snap := range eligible {
		if !snap.TakenAt.Before(start) && !snap.TakenAt.After(now) {
			window = append(window, snap)
		}
	}
	if len(window) < 3 {
		return 15, true
	}

	t0 := window[0].TakenAt
	n := float64(len(window))
	var sumX, sumY, sumXX, sumXY float64
	for _, snap := range window {
		x := snap.TakenAt.Sub(t0).Hours()
		y := snap.WeightKg
		sumX += x
		sumY += y
		sumXX += x * x
		sumXY += x * y
	}
	denom := n*sumXX - sumX*sumX
	if denom == 0 {
		return 15, true
	}
	slopePerHour := (n*sumXY - sumX*sumY) / denom
	slopePerWeek := slopePerHour * 24 * 7

	switch direction {
	case "lose":
		return losePoints(slopePerWeek), false
	case "gain":
		return gainPoints(slopePerWeek), false
	default:
		return maintainPoints(slopePerWeek), false
	}
}

func losePoints(slope float64) float64 {
	switch {
	case slope <= -0.25:
		return 30
	case slope < 0:
		return 15 + (-slope/0.25)*15
	case slope < 0.25:
		return 15 * (1 - slope/0.25)
	default:
		return 0
	}
}

func gainPoints(slope float64) float64 {
	switch {
	case slope >= 0.25:
		return 30
	case slope > 0:
		return 15 + (slope/0.25)*15
	case slope > -0.25:
		return 15 * (1 + slope/0.25)
	default:
		return 0
	}
}

func maintainPoints(slope float64) float64 {
	abs := math.Abs(slope)
	switch {
	case abs <= 0.1:
		return 30
	case abs >= 0.5:
		return 0
	default:
		return 30 * (0.5 - abs) / (0.5 - 0.1)
	}
}

func consistencyPoints(eligible []Snapshot, now time.Time) float64 {
	start := now.Add(-consistencyWindow)
	count := 0
	for _, snap := range eligible {
		if !snap.TakenAt.Before(start) && !snap.TakenAt.After(now) {
			count++
		}
	}
	switch {
	case count >= 4:
		return 20
	case count >= 2:
		return 10
	case count == 1:
		return 5
	default:
		return 0
	}
}
