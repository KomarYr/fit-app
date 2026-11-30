package scale

import (
	"math"
	"time"
)

// Kind distinguishes a live (still settling) reading from a final one.
type Kind uint8

const (
	KindLive Kind = iota
	KindFinal
)

// Reading is one weight sample from the scale, ready for a caller.
type Reading struct {
	Kind            Kind
	WeightKg        float64
	ImpedanceOhm    float64 // final only
	ImpedanceLowOhm float64 // final only
	ProfileID       int     // scale slot 1...8
	Stable          bool
	At              time.Time
}

// toReading maps a parsed event onto the public type.
// ok is false for raw events, which are not readings.
func toReading(ev *scaleEvent, now time.Time) (Reading, bool) {
	switch ev.EventType {
	case "live":
		return Reading{
			Kind:     KindLive,
			WeightKg: toTenth(ev.WeightKg),
			Stable:   ev.Stable,
			At:       now,
		}, true
	case "final":
		return Reading{
			Kind:            KindFinal,
			WeightKg:        toTenth(ev.WeightKg),
			ImpedanceOhm:    toTenth(ev.ImpedanceOhm),
			ImpedanceLowOhm: toTenth(ev.ImpedanceLowOhm),
			ProfileID:       ev.ProfileID,
			Stable:          ev.Stable,
			At:              time.Unix(int64(ev.Timestamp), 0),
		}, true
	default:
		return Reading{}, false
	}
}

// toTenth widens a wire float32 to float64 at its 0.1 resolution.
// float32(84.3) is actually 84.30000305…, and widening would store that
// noise in every Reading. The wire carries tenths, so round to tenths.
func toTenth(v float32) float64 {
	return math.Round(float64(v)*10) / 10
}
