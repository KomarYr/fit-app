// Package body is the body-composition domain. It owns the types and
// contracts; adapters such as postgres implement them, and body never imports
// a driver.
//
// The formulas below are ported from xiaomi-s400-live's body.py
// (https://github.com/nokistin/xiaomi-s400-live), which in turn credits
// mnm-matin/miscale. They are reverse-engineered approximations of what the
// Mi Home app shows, not medical measurements.
package body

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// Sex is the profile attribute the formulas need. The origin supports only
// male and female; an unknown value is rejected rather than guessed.
type Sex string

const (
	Male        Sex = "male"
	Female      Sex = "female"
	Unspecified Sex = "x"
)

// UserProfile is the part of the user's profile a composition estimate needs.
type UserProfile struct {
	Sex      Sex
	AgeYears int
	HeightCm int
}

// AgeAt returns the completed years between birthDate and at. It compares
// calendar dates, so the time of day is ignored. A 29 February birthday
// advances on 1 March in a non-leap year. A date before birth yields a
// negative age, which Validate rejects.
func AgeAt(birthDate, at time.Time) int {
	years := at.Year() - birthDate.Year()
	if at.Month() < birthDate.Month() ||
		(at.Month() == birthDate.Month() && at.Day() < birthDate.Day()) {
		years--
	}
	return years
}

// FormulaVersion names the behavior of Compute. It is stored next to a
// persisted estimate so an old row keeps its provenance when the formulas
// change. Bump it deliberately, in the same commit that changes the output.
const FormulaVersion = "s400-body-v1"

// BodyComposition is one estimate. Units are in the field comments because
// several values are percentages and several are kilograms. The JSON names
// are the storage and API contract; changing one needs a migration or a
// versioned response.
type BodyComposition struct {
	BMI            float64 `json:"bmi"`             // kg/m²
	IdealWeight    float64 `json:"ideal_weight_kg"` // kg
	BMR            int     `json:"bmr_kcal_day"`    // kcal/day
	FatPercent     float64 `json:"fat_percent"`     // % of weight
	WaterPercent   float64 `json:"water_percent"`   // % of weight
	ProteinPercent float64 `json:"protein_percent"` // % of weight
	MuscleMass     float64 `json:"muscle_mass_kg"`  // kg
	BoneMass       float64 `json:"bone_mass_kg"`    // kg
	VisceralFat    float64 `json:"visceral_fat"`    // unitless level, 1–50
	MetabolicAge   int     `json:"metabolic_age_years"`
	BodyType       int     `json:"body_type"` // 1–9
	BodyTypeName   string  `json:"body_type_name"`
}

var (
	// ErrInvalidProfile means the profile cannot be used by these formulas.
	ErrInvalidProfile = errors.New("body: invalid profile")
	// ErrInvalidMeasurement means the reading is missing or impossible.
	ErrInvalidMeasurement = errors.New("body: invalid measurement")
)

const (
	minAgeYears     = 0
	maxAgeYears     = 120
	minHeightCm     = 30
	maxHeightCm     = 250
	maxWeightKg     = 500
	maxImpedanceOhm = 5000
)

var bodyTypeNames = []string{
	"obese",
	"overweight",
	"thick-set",
	"lack-exercise",
	"balanced",
	"balanced-muscular",
	"skinny",
	"balanced-skinny",
	"skinny-muscular",
}

type fatPctScale struct {
	minAge, maxAge int
	female, male   [4]float64
}

var fatPctScales = []fatPctScale{
	{0, 12, [4]float64{12.0, 21.0, 30.0, 34.0}, [4]float64{7.0, 16.0, 25.0, 30.0}},
	{12, 14, [4]float64{15.0, 24.0, 33.0, 37.0}, [4]float64{7.0, 16.0, 25.0, 30.0}},
	{14, 16, [4]float64{18.0, 27.0, 36.0, 40.0}, [4]float64{7.0, 16.0, 25.0, 30.0}},
	{16, 18, [4]float64{20.0, 28.0, 37.0, 41.0}, [4]float64{7.0, 16.0, 25.0, 30.0}},
	{18, 40, [4]float64{21.0, 28.0, 35.0, 40.0}, [4]float64{11.0, 17.0, 22.0, 27.0}},
	{40, 60, [4]float64{22.0, 29.0, 36.0, 41.0}, [4]float64{12.0, 18.0, 23.0, 28.0}},
	{60, 100, [4]float64{23.0, 30.0, 37.0, 42.0}, [4]float64{14.0, 20.0, 25.0, 30.0}},
}

type muscleScale struct {
	heights map[Sex]int
	ranges  map[Sex][2]float64
}

var muscleScales = []muscleScale{
	{
		heights: map[Sex]int{Male: 170, Female: 160},
		ranges: map[Sex][2]float64{
			Female: {36.5, 42.6},
			Male:   {49.4, 59.5},
		},
	},
	{
		heights: map[Sex]int{Male: 160, Female: 150},
		ranges: map[Sex][2]float64{
			Female: {32.9, 37.6},
			Male:   {44.0, 52.5},
		},
	},
	{
		heights: map[Sex]int{Male: 0, Female: 0},
		ranges: map[Sex][2]float64{
			Female: {29.1, 34.8},
			Male:   {38.5, 46.6},
		},
	},
}

func clamp(value, low, high float64) float64 {
	return max(low, min(high, value))
}

// Validate checks the profile fields the formulas depend on.
func (p UserProfile) Validate() error {
	if p.Sex != Male && p.Sex != Female {
		return fmt.Errorf("%w: sex must be %q or %q, got %q", ErrInvalidProfile, Male, Female, p.Sex)
	}
	if p.AgeYears < minAgeYears || p.AgeYears > maxAgeYears {
		return fmt.Errorf("%w: age must be between %d and %d, got %d", ErrInvalidProfile, minAgeYears, maxAgeYears, p.AgeYears)
	}
	if p.HeightCm < minHeightCm || p.HeightCm > maxHeightCm {
		return fmt.Errorf("%w: height must be between %d and %d cm, got %d", ErrInvalidProfile, minHeightCm, maxHeightCm, p.HeightCm)
	}
	return nil
}

// SelectImpedance picks the value the formulas expect. The scale reports a
// high-frequency impedance and a low-frequency one; the origin uses the first
// that is present. ok is false when the reading has neither.
func SelectImpedance(impedanceOhm, impedanceLowOhm float64) (float64, bool) {
	if validNumber(impedanceOhm) {
		return impedanceOhm, true
	}
	if validNumber(impedanceLowOhm) {
		return impedanceLowOhm, true
	}
	return 0, false
}

// Compute returns a composition estimate for one measurement and profile.
// It rejects impossible profiles and measurements instead of producing NaN
// or Inf. The estimate is approximate and not a medical measurement.
func Compute(weightKg, impedanceOhm float64, profile UserProfile) (BodyComposition, error) {
	if err := profile.Validate(); err != nil {
		return BodyComposition{}, err
	}
	if !validNumber(weightKg) || weightKg > maxWeightKg {
		return BodyComposition{}, fmt.Errorf("%w: weight must be > 0 and <= %d kg, got %v", ErrInvalidMeasurement, maxWeightKg, weightKg)
	}
	if !validNumber(impedanceOhm) || impedanceOhm > maxImpedanceOhm {
		return BodyComposition{}, fmt.Errorf("%w: impedance must be > 0 and <= %d ohm, got %v", ErrInvalidMeasurement, maxImpedanceOhm, impedanceOhm)
	}

	fat := fatPercent(profile.HeightCm, profile.AgeYears, weightKg, impedanceOhm, profile.Sex)
	water := waterPercent(fat)
	bone := boneMass(profile.HeightCm, profile.AgeYears, weightKg, impedanceOhm, profile.Sex)
	muscle := muscleMass(weightKg, fat, bone, profile.Sex)
	protein := proteinPercent(weightKg, muscle, water)
	bodyTypeIndex := bodyType(profile.AgeYears, profile.HeightCm, fat, muscle, profile.Sex)

	return BodyComposition{
		BMI:            round(bmi(profile.HeightCm, weightKg), 1),
		IdealWeight:    round(idealWeight(profile.HeightCm, profile.Sex), 2),
		BMR:            int(math.RoundToEven(bmr(profile.HeightCm, profile.AgeYears, weightKg, profile.Sex))),
		FatPercent:     round(fat, 1),
		WaterPercent:   round(water, 1),
		ProteinPercent: round(protein, 1),
		MuscleMass:     round(muscle, 2),
		BoneMass:       round(bone, 2),
		VisceralFat:    round(visceralFat(profile.HeightCm, profile.AgeYears, weightKg, profile.Sex), 2),
		MetabolicAge:   int(math.RoundToEven(metabolicAge(profile.HeightCm, profile.AgeYears, weightKg, impedanceOhm, profile.Sex))),
		BodyType:       bodyTypeIndex + 1,
		BodyTypeName:   bodyTypeNames[bodyTypeIndex],
	}, nil
}

func validNumber(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0
}

func round(value float64, places int) float64 {
	scale := math.Pow10(places)
	return math.RoundToEven(value*scale) / scale
}

func fatScaleForAge(age int, sex Sex) [4]float64 {
	for _, pct := range fatPctScales {
		if pct.minAge <= age && age < pct.maxAge {
			if sex == Female {
				return pct.female
			}
			return pct.male
		}
	}
	if sex == Female {
		return fatPctScales[len(fatPctScales)-1].female
	}
	return fatPctScales[len(fatPctScales)-1].male
}

func muscleScaleForHeight(heightCm int, sex Sex) [2]float64 {
	for _, ms := range muscleScales {
		if heightCm >= ms.heights[sex] {
			return ms.ranges[sex]
		}
	}
	return muscleScales[len(muscleScales)-1].ranges[sex]
}

func lbm(heightCm, age int, weightKg, impedance float64) float64 {
	lbm := (float64(heightCm) * 9.058 / 100.0) * (float64(heightCm) / 100.0)
	lbm += weightKg*0.32 + 12.226
	lbm -= impedance * 0.0068
	lbm -= float64(age) * 0.0542
	return lbm
}

func fatPercent(heightCm, age int, weightKg, impedance float64, sex Sex) float64 {
	adjust := 0.8
	if sex == Female {
		if age <= 49 {
			adjust = 9.25
		} else {
			adjust = 7.25
		}
	}
	lbm := lbm(heightCm, age, weightKg, impedance)
	coef := 1.0
	switch {
	case sex == Male && weightKg < 61:
		coef = 0.98
	case sex == Female && weightKg > 60:
		if heightCm > 160 {
			coef = 1.03
		} else {
			coef = 0.96
		}
	case sex == Female && weightKg < 50:
		if heightCm > 160 {
			coef = 1.03
		} else {
			coef = 1.02
		}
	}
	fatPct := (1.0 - ((lbm-adjust)*coef)/weightKg) * 100.0
	if fatPct > 63 {
		fatPct = 75
	}
	return clamp(fatPct, 5, 75)
}

func waterPercent(fatPct float64) float64 {
	water := (100.0 - fatPct) * 0.7
	coef := 0.98
	if water <= 50 {
		coef = 1.02
	}
	if water*coef >= 65 {
		water = 75
	}
	return clamp(water*coef, 35, 75)
}

func bmi(heightCm int, weightKg float64) float64 {
	heightM := float64(heightCm) / 100.0
	return clamp(weightKg/(heightM*heightM), 10, 90)
}

func bmr(heightCm, age int, weightKg float64, sex Sex) float64 {
	if sex == Male {
		bmr := 877.8 + (weightKg * 14.916) - (float64(heightCm) * 0.726) - (float64(age) * 8.976)
		if bmr > 2322 {
			bmr = 5000
		}
		return clamp(bmr, 500, 10000)
	}
	bmr := 864.6 + (weightKg * 10.2036) - (float64(heightCm) * 0.39336) - (float64(age) * 6.204)
	if bmr > 2996 {
		bmr = 5000
	}
	return clamp(bmr, 500, 10000)
}

func idealWeight(heightCm int, sex Sex) float64 {
	if sex == Male {
		return (float64(heightCm) - 80) * 0.7
	}
	return (float64(heightCm) - 70) * 0.6
}

func metabolicAge(heightCm, age int, weightKg, impedance float64, sex Sex) float64 {
	if sex == Male {
		ma := (float64(heightCm)*-0.7471 + weightKg*0.9161 + float64(age)*0.4184 + impedance*0.0517 + 54.2267)
		return clamp(ma, 15, 80)
	}
	ma := (float64(heightCm)*-1.1165 + weightKg*1.5784 + float64(age)*0.4615 + impedance*0.0415 + 83.2548)
	return clamp(ma, 15, 80)
}

func visceralFat(heightCm, age int, weightKg float64, sex Sex) float64 {
	sub := 0.765 + float64(heightCm)*-0.0015
	vf := (((float64(heightCm) * 0.143) - weightKg*sub) * -1) + (float64(age) * 0.15) - 5.0
	switch {
	case sex == Female:
		if weightKg > (13-(float64(heightCm)*0.5))*-1 {
			sub2 := ((float64(heightCm) * 1.45) + (float64(heightCm)*0.1158)*float64(heightCm)) - 120
			sub = weightKg * 500 / sub2
			vf = (sub - 6) + (float64(age) * 0.07)
		} else {
			sub = 0.691 + (float64(heightCm) * -0.0024) + (float64(heightCm) * -0.0024)
			vf = (((float64(heightCm) * 0.027) - sub*weightKg) * -1) + (float64(age) * 0.07) - float64(age)
		}
	case float64(heightCm) < weightKg*1.6:
		sub = ((float64(heightCm) * 0.4) - (float64(heightCm) * (float64(heightCm) * 0.0826))) * -1
		vf = ((weightKg * 305) / (sub + 48)) - 2.9 + (float64(age) * 0.15)
	}
	return clamp(vf, 1, 50)
}

func boneMass(heightCm, age int, weightKg, impedance float64, sex Sex) float64 {
	lbm := lbm(heightCm, age, weightKg, impedance)
	base := 0.245691014
	if sex == Male {
		base = 0.18016894
	}
	bm := (base - (lbm * 0.05158)) * -1
	if bm > 2.2 {
		bm += 0.1
	} else {
		bm -= 0.1
	}
	if sex == Female && bm > 5.1 {
		bm = 8
	} else if sex == Male && bm > 5.2 {
		bm = 8
	}
	return clamp(bm, 0.5, 8)
}

func muscleMass(weightKg, fatPct, boneMass float64, sex Sex) float64 {
	mm := weightKg - (fatPct*0.01)*weightKg - boneMass
	if sex == Female && mm >= 84 {
		mm = 120
	} else if sex == Male && mm >= 93.5 {
		mm = 120
	}
	return clamp(mm, 10, 120)
}

func proteinPercent(weightKg, muscleMass, waterPct float64) float64 {
	p := (muscleMass/weightKg)*100.0 - waterPct
	return clamp(p, 5, 32)
}

func bodyType(age, heightCm int, fatPct, muscleMass float64, sex Sex) int {
	fatScale := fatScaleForAge(age, sex)
	factor := 1
	switch {
	case fatPct > fatScale[2]:
		factor = 0
	case fatPct < fatScale[1]:
		factor = 2
	}
	muscle := muscleScaleForHeight(heightCm, sex)
	if muscleMass > muscle[1] {
		return 2 + factor*3
	}
	if muscleMass < muscle[0] {
		return factor * 3
	}
	return 1 + factor*3
}
