package scale

import (
	"errors"
	"slices"
)

var ErrTimeout = errors.New("timeout")

type Reassembler struct {
	expected int
	buf      []byte
}

// Takes one CMTP notification, reply is what to write back to CMTP(or nil)
// full is a complete ciphertext when the last frame arrived(or nill)
func (r *Reassembler) Feed(data []byte) (reply, full []byte) {
	// 1. Header 00 00 00 SS LL 00: len>=6, data[:3]==00 00 00, data[5]==0
	if len(data) >= 6 &&
		slices.Equal(data[:3], []byte{0x00, 0x00, 0x00}) &&
		data[5] == 0 {
		r.expected = int(data[4])
		r.buf = nil
		return RcvRdy, nil // header handled
	}

	// 2. Data Frame NN 00 <payload>: len>=2, data[1]==0, r.expected>0
	if len(data) >= 2 && data[1] == 0 && r.expected > 0 {
		r.buf = append(r.buf, data[2:]...)

		if int(data[0]) >= r.expected {
			full = r.buf
			reply = RcvOk
			r.expected = 0
			r.buf = nil
		}
	}
	return reply, full
}
