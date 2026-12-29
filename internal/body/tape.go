package body

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// ErrTapeNotFound means no tape measurement has been saved for that week.
var ErrTapeNotFound = errors.New("body: tape measurement not found")

const (
	// TapeFormulaVersion names the U.S. Navy circumference formula and its
	// centimeter-to-inch conversion. It is stored with every frozen estimate
	// so an old row keeps its provenance when the formula changes.
	TapeFormulaVersion = "navy-v1"

	// MinTapeCircumferenceCm and MaxTapeCircumferenceCm bound the raw tape
	// measurements. The schema stores numeric(5,1), so 0.1 cm is the smallest
	// representable positive value; the database CHECK is the backstop.
	MinTapeCircumferenceCm = 0.1
	MaxTapeCircumferenceCm = 300.0
	// MinTapeBodyFatPct and MaxTapeBodyFatPct are the plausible output bounds
	// for a circumference estimate. Inputs outside them are not a usable
	// formula result.
	MinTapeBodyFatPct = 2.0
	MaxTapeBodyFatPct = 80.0

	cmPerInch = 2.54
)

// TapeEstimate is the frozen Navy tape formula result stored with a week's raw
// measurements. The profile sex and height used at save time are copied here
// so later profile edits never rewrite the estimate.
type TapeEstimate struct {
	FormulaSex     Sex
	HeightCmUsed   int
	FormulaVersion string
	BodyFatPct     float64
}

// TapeMeasurement is one Monday week's raw tape entry and optional frozen Navy
// estimate. Raw measurements are always in centimeters. HipCm is optional for
// men and required for a female Navy estimate. Estimate is nil when the formula
// is unavailable; the raw tape row is kept either way.
type TapeMeasurement struct {
	ID         int64
	WeekStart  time.Time
	MeasuredOn time.Time
	NeckCm     float64
	WaistCm    float64
	HipCm      *float64
	Estimate   *TapeEstimate
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func validTapeCm(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= MinTapeCircumferenceCm && v <= MaxTapeCircumferenceCm
}

// ValidateTapeRaw checks the raw circumference fields that are always stored.
// A nil hip is allowed at the raw layer; the formula decides whether the sex
// needs it.
func ValidateTapeRaw(neckCm, waistCm float64, hipCm *float64) error {
	if !validTapeCm(neckCm) {
		return fmt.Errorf("%w: neck_cm must be between %.1f and %.0f, got %v", ErrInvalidMeasurement, MinTapeCircumferenceCm, MaxTapeCircumferenceCm, neckCm)
	}
	if !validTapeCm(waistCm) {
		return fmt.Errorf("%w: waist_cm must be between %.1f and %.0f, got %v", ErrInvalidMeasurement, MinTapeCircumferenceCm, MaxTapeCircumferenceCm, waistCm)
	}
	if hipCm != nil && !validTapeCm(*hipCm) {
		return fmt.Errorf("%w: hip_cm must be between %.1f and %.0f, got %v", ErrInvalidMeasurement, MinTapeCircumferenceCm, MaxTapeCircumferenceCm, *hipCm)
	}
	return nil
}

// ComputeNavyTape calculates the U.S. Navy circumference body-fat estimate.
// Measurements are in centimeters and converted explicitly to inches because
// the published formula uses inches.
//
// Men use neck, waist and height:
//
// %fat = 495 / (1.0324 - 0.19077*log10(waist-neck) + 0.15456*log10(height)) - 450
//
// Women additionally require hip:
// %fat = 495 / (1.29579 - 0.35004*log10(waist+hip-neck) + 0.22100*log10(height)) - 450
// Missing or invalid profile fields (sex "x", bad height), missing female hip,
// non-positive log arguments, or implausible output return an error. Callers
// store the raw tape row with no frozen estimate in that case.
func ComputeNavyTape(sex Sex, heightCm int, neckCm, waistCm, hipCm float64) (TapeEstimate, error) {
	if sex != Male && sex != Female {
		return TapeEstimate{}, fmt.Errorf("%w: sex must be %q or %q, got %q", ErrInvalidProfile, Male, Female, sex)
	}
	if heightCm < minHeightCm || heightCm > maxHeightCm {
		return TapeEstimate{}, fmt.Errorf("%w: height must be between %d and %d cm, got %d", ErrInvalidProfile, minHeightCm, maxHeightCm, heightCm)
	}
	if !validTapeCm(neckCm) {
		return TapeEstimate{}, fmt.Errorf("%w: neck_cm must be between %.1f and %.0f, got %v", ErrInvalidMeasurement, MinTapeCircumferenceCm, MaxTapeCircumferenceCm, neckCm)
	}
	if !validTapeCm(waistCm) {
		return TapeEstimate{}, fmt.Errorf("%w: waist_cm must be between %.1f and %.0f, got %v", ErrInvalidMeasurement, MinTapeCircumferenceCm, MaxTapeCircumferenceCm, waistCm)
	}

	heightIn := float64(heightCm) / cmPerInch
	neckIn := neckCm / cmPerInch
	waistIn := waistCm / cmPerInch

	var bodyFat float64
	if sex == Female {
		if !validTapeCm(hipCm) {
			return TapeEstimate{}, fmt.Errorf("%w: hip_cm is required for the female formula and must be between %.1f and %.0f, got %v", ErrInvalidMeasurement, MinTapeCircumferenceCm, MaxTapeCircumferenceCm, hipCm)
		}
		hipIn := hipCm / cmPerInch
		diff := waistIn + hipIn - neckIn
		if diff <= 0 {
			return TapeEstimate{}, fmt.Errorf("%w: waist_cm + hip_cm must be greater than neck_cm", ErrInvalidMeasurement)
		}
		denom := 1.29579 - 0.35004*math.Log10(diff) + 0.22100*math.Log10(heightIn)
		if denom <= 0 {
			return TapeEstimate{}, fmt.Errorf("%w: circumference formula is outside its log domain", ErrInvalidMeasurement)
		}
		bodyFat = 495/denom - 450
	} else {
		diff := waistIn - neckIn
		if diff <= 0 {
			return TapeEstimate{}, fmt.Errorf("%w: waist_cm must be greater than neck_cm", ErrInvalidMeasurement)
		}
		denom := 1.0324 - 0.19077*math.Log10(diff) + 0.15456*math.Log10(heightIn)
		if denom <= 0 {
			return TapeEstimate{}, fmt.Errorf("%w: circumference formula is outside its log domain", ErrInvalidMeasurement)
		}
		bodyFat = 495/denom - 450
	}

	if math.IsNaN(bodyFat) || math.IsInf(bodyFat, 0) {
		return TapeEstimate{}, fmt.Errorf("%w: circumference formula produced a non-finite result", ErrInvalidMeasurement)
	}
	pct := round(bodyFat, 1)
	if pct < MinTapeBodyFatPct || pct > MaxTapeBodyFatPct {
		return TapeEstimate{}, fmt.Errorf("%w: body fat %.1f%% is outside the plausible %.0f-%.0f%% range", ErrInvalidMeasurement, pct, MinTapeBodyFatPct, MaxTapeBodyFatPct)
	}
	return TapeEstimate{
		FormulaSex:     sex,
		HeightCmUsed:   heightCm,
		FormulaVersion: TapeFormulaVersion,
		BodyFatPct:     pct,
	}, nil
}
