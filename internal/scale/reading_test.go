package scale

import (
	"testing"
	"time"
)

func TestToReading(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)

	cases := []struct {
		name   string
		ev     *ScaleEvent
		result Reading
		ok     bool
	}{
		{
			name: "live",
			ev:   &ScaleEvent{EventType: "live", WeightKG: 78.9, Stable: true},
			result: Reading{
				Kind:     KindLive,
				WeightKg: 78.9,
				Stable:   true,
				At:       now,
			},
			ok: true,
		},
		{
			name: "final",
			ev: &ScaleEvent{
				EventType:       "final",
				WeightKG:        78.9,
				Stable:          true,
				ImpedanceOhm:    500.3,
				ImpedanceLowOhm: 250.1,
				ProfileId:       1,
				Timestamp:       1_700_000_000,
			},
			result: Reading{
				Kind:            KindFinal,
				WeightKg:        78.9,
				Stable:          true,
				ImpedanceOhm:    500.3,
				ImpedanceLowOhm: 250.1,
				ProfileID:       1,
				At:              now,
			},
			ok: true,
		},
		{
			name: "raw is not a reading",
			ev:   &ScaleEvent{EventType: "raw"},
		},
		{
			name: "empty scale event",
			ev:   &ScaleEvent{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := toReading(tc.ev, now)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if ok && got != tc.result {
				t.Fatalf("got: %+v\nwant: %+v", got, tc.result)
			}
		})
	}
}
