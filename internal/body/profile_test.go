package body

import (
	"testing"
	"time"
)

func TestEstimate(t *testing.T) {
	at := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	profile := Profile{
		Sex:       Male,
		BirthDate: time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
		HeightCm:  175,
	}

	want, err := Compute(84.3, 512.4, UserProfile{
		Sex:      Male,
		AgeYears: 36,
		HeightCm: 175,
	})
	if err != nil {
		t.Fatalf("Compute() error = %v", err)
	}

	got, ok := Estimate(84.3, 512.4, 498.1, profile, at)
	if !ok {
		t.Fatal("Estimate() ok = false, want true")
	}
	if got != want {
		t.Fatalf("Estimate() = %+v, want %+v", got, want)
	}
	if got.BMI != want.BMI {
		t.Fatalf("Estimate() BMI = %v, want %v", got.BMI, want.BMI)
	}
}

func TestEstimateFallsBackToLowImpedance(t *testing.T) {
	at := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	profile := Profile{
		Sex:       Female,
		BirthDate: time.Date(1992, time.February, 2, 0, 0, 0, 0, time.UTC),
		HeightCm:  165,
	}

	got, ok := Estimate(62.5, 0, 498.1, profile, at)
	if !ok {
		t.Fatal("Estimate() ok = false, want true")
	}
	want, err := Compute(62.5, 498.1, UserProfile{
		Sex:      Female,
		AgeYears: 34,
		HeightCm: 165,
	})
	if err != nil {
		t.Fatalf("Compute() error = %v", err)
	}
	if got != want {
		t.Fatalf("Estimate() = %+v, want %+v", got, want)
	}
}

func TestEstimateUnavailable(t *testing.T) {
	at := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	valid := Profile{
		Sex:       Male,
		BirthDate: time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
		HeightCm:  175,
	}

	tests := []struct {
		name      string
		weight    float64
		high, low float64
		profile   Profile
		at        time.Time
	}{
		{name: "no impedance", weight: 84.3, profile: valid, at: at},
		{name: "unspecified sex", weight: 84.3, high: 512.4, profile: Profile{Sex: Unspecified, BirthDate: valid.BirthDate, HeightCm: 175}, at: at},
		{name: "reading before birth", weight: 84.3, high: 512.4, profile: valid, at: time.Date(1989, time.December, 31, 0, 0, 0, 0, time.UTC)},
		{name: "height too low", weight: 84.3, high: 512.4, profile: Profile{Sex: Male, BirthDate: valid.BirthDate, HeightCm: 29}, at: at},
		{name: "impedance too high", weight: 84.3, high: 5001, profile: valid, at: at},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := Estimate(tc.weight, tc.high, tc.low, tc.profile, tc.at); ok {
				t.Fatal("Estimate() ok = true, want false")
			}
		})
	}
}
