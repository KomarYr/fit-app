package scale

import (
	"bytes"
	"strconv"
	"strings"
)

// Either a 'live' frame (weight updating) or 'final' (full body comp dump).
type scaleEvent struct {
	EventType       string
	WeightKg        float32
	Stable          bool
	ImpedanceOhm    float32           // final-only
	ImpedanceLowOhm float32           // final-only
	ProfileID       int               // final-only
	Timestamp       int               // final-only (device unix time)
	BodyComposition map[string]string // final-only
	RawPlaintext    []byte            // return always
}

// Parse a decrypted CMTP plaintext into structured fields.
func parsePayload(payload []byte) *scaleEvent {
	/*
			Format (yunmai.scales.ms104 / S400):
		        LL 20 CC 00 07 08 PP 00 01 PP 00 SS a0 <ascii_csv>
		    Live (2 fields): "weight_x10,stable_flag"
		    Final (32 fields): "0,0,profile,weight_x10,stable,2,unix_ts,0..0,imp_x10,imp_low_x10"
	*/
	raw := &scaleEvent{EventType: "raw", RawPlaintext: payload}

	index := bytes.IndexByte(payload, byte(0xA0))
	if index < 0 {
		return raw
	}

	s := trimString(string(payload[index+1:]))
	parts := strings.Split(s, ",")

	if len(parts) == 2 {
		w, ok := toInt(parts[0])
		if !ok {
			return raw
		}
		return &scaleEvent{
			EventType:    "live",
			WeightKg:     float32(w) / 10,
			Stable:       parts[1] == "1",
			RawPlaintext: payload,
		}
	}
	if len(parts) >= 8 {
		w, ok := toInt(parts[3])
		if !ok {
			return raw
		}
		imp, _ := toInt(parts[len(parts)-2])
		impLow, _ := toInt(parts[len(parts)-1])
		id, _ := toInt(parts[2])
		timestamp, _ := toInt(parts[6])

		return &scaleEvent{
			EventType:       "final",
			ProfileID:       id,
			WeightKg:        float32(w) / 10,
			Stable:          parts[4] == "1",
			Timestamp:       timestamp,
			ImpedanceOhm:    float32(imp) / 10,
			ImpedanceLowOhm: float32(impLow) / 10,
			RawPlaintext:    payload,
		}
	}

	return &scaleEvent{
		EventType:    "raw",
		RawPlaintext: payload,
	}
}

func trimString(s string) string {
	return strings.TrimSpace(strings.TrimRight(s, "\x00"))
}

func toInt(p string) (int, bool) {
	i, err := strconv.Atoi(p)
	return i, err == nil
}
