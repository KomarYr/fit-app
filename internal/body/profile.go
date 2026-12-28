package body

import (
	"errors"
	"time"
)

// ErrProfileNotFound means the singleton profile row has not been created yet.
// Saving a snapshot without a profile still works; the estimate stays absent.
var ErrProfileNotFound = errors.New("body: profile not found")

// Profile is the single stored user profile (the profile table enforces id = 1).
// The composition estimate needs the sex, birth date and height; the goal
// fields are kept for the score and settings work that follows.
type Profile struct {
	Sex           Sex
	BirthDate     time.Time
	HeightCm      int
	GoalDirection string
	GoalWeightKg  *float64
	Timezone      string
}

// Estimate builds the composition estimate for a reading and profile at the
// time the reading was taken. ok is false when the estimate is unavailable:
// a manual entry has no usable impedance, or the profile cannot be estimated
// (sex "x", an age before birth, or invalid height/measurement). The caller
// stores the estimate and FormulaVersion together, or neither.
func Estimate(weightKg, impedanceOhm, impedanceLowOhm float64, p Profile, at time.Time) (BodyComposition, bool) {
	impedance, ok := SelectImpedance(impedanceOhm, impedanceLowOhm)
	if !ok {
		return BodyComposition{}, false
	}
	composition, err := Compute(weightKg, impedance, UserProfile{
		Sex:      p.Sex,
		AgeYears: AgeAt(p.BirthDate, at),
		HeightCm: p.HeightCm,
	})
	if err != nil {
		return BodyComposition{}, false
	}
	return composition, true
}
