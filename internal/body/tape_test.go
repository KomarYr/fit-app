package body

import (
	"errors"
	"math"
	"testing"
)

func TestComputeNavyTape(t *testing.T) {
	tests := []struct {
		name     string
		sex      Sex
		heightCm int
		neckCm   float64
		waistCm  float64
		hipCm    float64
		wantPct  float64
	}{
		{
			name:     "male neck waist height",
			sex:      Male,
			heightCm: 175,
			neckCm:   38,
			waistCm:  90,
			wantPct:  14.2,
		},
		{
			name:     "male ignores hip",
			sex:      Male,
			heightCm: 175,
			neckCm:   38,
			waistCm:  90,
			hipCm:    105,
			wantPct:  14.2,
		},
		{
			name:     "female neck waist hip height",
			sex:      Female,
			heightCm: 165,
			neckCm:   33,
			waistCm:  85,
			hipCm:    105,
			wantPct:  12.9,
		},
		{
			name:     "female uses hip in circumference sum",
			sex:      Female,
			heightCm: 170,
			neckCm:   34,
			waistCm:  90,
			hipCm:    110,
			wantPct:  15.3,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ComputeNavyTape(tc.sex, tc.heightCm, tc.neckCm, tc.waistCm, tc.hipCm)
			if err != nil {
				t.Fatalf("ComputeNavyTape() error = %v", err)
			}
			if got.BodyFatPct != tc.wantPct {
				t.Errorf("BodyFatPct = %v, want %v", got.BodyFatPct, tc.wantPct)
			}
			if got.FormulaSex != tc.sex {
				t.Errorf("FormulaSex = %q, want %q", got.FormulaSex, tc.sex)
			}
			if got.HeightCmUsed != tc.heightCm {
				t.Errorf("HeightCmUsed = %d, want %d", got.HeightCmUsed, tc.heightCm)
			}
			if got.FormulaVersion != TapeFormulaVersion {
				t.Errorf("FormulaVersion = %q, want %q", got.FormulaVersion, TapeFormulaVersion)
			}
		})
	}
}

func TestComputeNavyTapeUnavailable(t *testing.T) {
	tests := []struct {
		name     string
		sex      Sex
		heightCm int
		neckCm   float64
		waistCm  float64
		hipCm    float64
		wantErr  error
	}{
		{
			name:     "missing sex",
			sex:      "",
			heightCm: 175,
			neckCm:   38,
			waistCm:  90,
			wantErr:  ErrInvalidProfile,
		},
		{
			name:     "sex x",
			sex:      Unspecified,
			heightCm: 175,
			neckCm:   38,
			waistCm:  90,
			wantErr:  ErrInvalidProfile,
		},
		{
			name:     "missing height",
			sex:      Male,
			heightCm: 0,
			neckCm:   38,
			waistCm:  90,
			wantErr:  ErrInvalidProfile,
		},
		{
			name:     "height below range",
			sex:      Male,
			heightCm: 29,
			neckCm:   38,
			waistCm:  90,
			wantErr:  ErrInvalidProfile,
		},
		{
			name:     "height above range",
			sex:      Female,
			heightCm: 251,
			neckCm:   33,
			waistCm:  85,
			hipCm:    105,
			wantErr:  ErrInvalidProfile,
		},
		{
			name:     "female missing hip",
			sex:      Female,
			heightCm: 165,
			neckCm:   33,
			waistCm:  85,
			hipCm:    0,
			wantErr:  ErrInvalidMeasurement,
		},
		{
			name:     "zero neck",
			sex:      Male,
			heightCm: 175,
			neckCm:   0,
			waistCm:  90,
			wantErr:  ErrInvalidMeasurement,
		},
		{
			name:     "neck below stored precision",
			sex:      Male,
			heightCm: 175,
			neckCm:   0.04,
			waistCm:  90,
			wantErr:  ErrInvalidMeasurement,
		},
		{
			name:     "negative waist",
			sex:      Male,
			heightCm: 175,
			neckCm:   38,
			waistCm:  -1,
			wantErr:  ErrInvalidMeasurement,
		},
		{
			name:     "NaN waist",
			sex:      Male,
			heightCm: 175,
			neckCm:   38,
			waistCm:  math.NaN(),
			wantErr:  ErrInvalidMeasurement,
		},
		{
			name:     "infinite neck",
			sex:      Male,
			heightCm: 175,
			neckCm:   math.Inf(1),
			waistCm:  90,
			wantErr:  ErrInvalidMeasurement,
		},
		{
			name:     "circumference over max",
			sex:      Male,
			heightCm: 175,
			neckCm:   38,
			waistCm:  301,
			wantErr:  ErrInvalidMeasurement,
		},
		{
			name:     "male waist not greater than neck",
			sex:      Male,
			heightCm: 175,
			neckCm:   40,
			waistCm:  40,
			wantErr:  ErrInvalidMeasurement,
		},
		{
			name:     "female waist plus hip not greater than neck",
			sex:      Female,
			heightCm: 165,
			neckCm:   90,
			waistCm:  40,
			hipCm:    50,
			wantErr:  ErrInvalidMeasurement,
		},
		{
			name:     "body fat above plausible range",
			sex:      Male,
			heightCm: 150,
			neckCm:   1,
			waistCm:  300,
			wantErr:  ErrInvalidMeasurement,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ComputeNavyTape(tc.sex, tc.heightCm, tc.neckCm, tc.waistCm, tc.hipCm)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ComputeNavyTape() error = %v, want %v", err, tc.wantErr)
			}
			if got != (TapeEstimate{}) {
				t.Errorf("ComputeNavyTape() = %+v, want zero unavailable estimate", got)
			}
		})
	}
}

func TestValidateTapeRaw(t *testing.T) {
	hip := 95.0
	if err := ValidateTapeRaw(38, 85, nil); err != nil {
		t.Errorf("ValidateTapeRaw(no hip) error = %v", err)
	}
	if err := ValidateTapeRaw(38, 85, &hip); err != nil {
		t.Errorf("ValidateTapeRaw(with hip) error = %v", err)
	}
	badHip := 0.0
	if err := ValidateTapeRaw(38, 85, &badHip); !errors.Is(err, ErrInvalidMeasurement) {
		t.Errorf("ValidateTapeRaw(zero hip) error = %v, want ErrInvalidMeasurement", err)
	}
	if err := ValidateTapeRaw(0, 85, &hip); !errors.Is(err, ErrInvalidMeasurement) {
		t.Errorf("ValidateTapeRaw(zero neck) error = %v, want ErrInvalidMeasurement", err)
	}
}
