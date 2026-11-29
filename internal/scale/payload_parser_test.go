package scale

import (
	"testing"
)

func TestPayloadParser(t *testing.T) {
	cases := []struct {
		name    string
		payload []byte
		result  *ScaleEvent
	}{
		{
			name:    "live test",
			payload: MustHex(t, "0a2001000708010001010000a03738392c31"),
			result: &ScaleEvent{
				EventType: "live",
				WeightKG:  78.9,
				Stable:    true,
			},
		},
		{
			name:    "live test with zero bytes at the end",
			payload: MustHex(t, "0a2001000708010001010000a03738392c310000"),
			result: &ScaleEvent{
				EventType: "live",
				WeightKG:  78.9,
				Stable:    true,
			},
		},
		{
			name:    "final test",
			payload: MustHex(t, "0a2001000708010001010000a0302c302c312c3738392c312c322c313735393530303030302c302c302c302c302c343537302c34313230"),
			result: &ScaleEvent{
				EventType:       "final",
				WeightKG:        78.9,
				Stable:          true,
				ProfileId:       1,
				Timestamp:       1759500000,
				ImpedanceOhm:    457.0,
				ImpedanceLowOhm: 412.0,
			},
		},
		{
			name:    "live weight -0.5 test",
			payload: MustHex(t, "0a2001000708010001010000a02d352c31"),
			result: &ScaleEvent{
				EventType: "live",
				WeightKG:  -0.5,
				Stable:    true,
			},
		},
		{
			name:    "raw event test",
			payload: MustHex(t, "0a20010007080100010100003738392c31"),
			result:  &ScaleEvent{EventType: "raw"},
		},
		{
			name:    "raw event test not weight -0.1",
			payload: MustHex(t, "0a2001000708010001010000a06162632c31"),
			result:  &ScaleEvent{EventType: "raw"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			event := ParsePayload(tc.payload)
			if tc.result.EventType != event.EventType ||
				tc.result.ImpedanceLowOhm != event.ImpedanceLowOhm ||
				tc.result.ImpedanceOhm != event.ImpedanceOhm ||
				tc.result.ProfileId != event.ProfileId ||
				tc.result.Stable != event.Stable ||
				tc.result.Timestamp != event.Timestamp ||
				tc.result.WeightKG != event.WeightKG {
				t.Errorf("Scale Event mismatch (-want: %v\n +got: %v)", tc.result, event)
			}
		})
	}
}
