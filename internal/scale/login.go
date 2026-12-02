package scale

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"time"
)

type Link interface {
	Write(id ID, data []byte) error
	Wait(id ID, d time.Duration) ([]byte, error)
}

const (
	chSize int           = 18
	delay  time.Duration = 50 * time.Millisecond
)

func bleLogin(tr Link, token []byte, loginTimeout time.Duration) (*sessionKeys, error) {
	if len(token) != 12 {
		return nil, fmt.Errorf("token must be 12 bytes")
	}

	// Send CMD Login + random key
	err := tr.Write(UPNP, cmdLogin)
	if err != nil {
		return nil, fmt.Errorf("write CmdLogin: %w", err)
	}
	err = tr.Write(AVDTP, cmdSendKey)
	if err != nil {
		return nil, fmt.Errorf("write CmdSendKey: %w", err)
	}

	rdy, err := tr.Wait(AVDTP, loginTimeout)
	if err != nil {
		return nil, fmt.Errorf("wait for AVDTP: %w", err)
	}

	appRand := make([]byte, 16) // new session key=appRand
	_, err = rand.Read(appRand)
	if err != nil {
		return nil, fmt.Errorf("generate appRand: %w", err)
	}

	if !slices.Equal(rdy, rcvRdy) {
		return nil, fmt.Errorf("expected RcvRdy after CmdSendKey, got %x", rdy)
	}

	err = writeParcel(tr, AVDTP, appRand, chSize, delay)
	if err != nil {
		return nil, fmt.Errorf("write appRand parcel: %w", err)
	}

	ok, err := tr.Wait(AVDTP, loginTimeout)
	if err != nil {
		return nil, fmt.Errorf("wait after send appRand parcel: %w", err)
	}
	if !slices.Equal(ok, rcvOk) {
		return nil, fmt.Errorf("expected RcvOk, got %x", ok)
	}

	// Receive device rand key + remote info (HMAC)
	devRand, err := receiveMultiframe(tr, AVDTP, loginTimeout)
	if err != nil {
		return nil, fmt.Errorf("receive devRand: %w", err)
	}
	if len(devRand) != 16 {
		return nil, fmt.Errorf("dev rand len must 16, got %d", len(devRand))
	}

	remoteInfo, err := receiveMultiframe(tr, AVDTP, loginTimeout)
	if err != nil {
		return nil, fmt.Errorf("receive remoteInfo: %w", err)
	}
	if len(remoteInfo) != 32 {
		return nil, fmt.Errorf("remote info len must 32, got %d", len(remoteInfo))
	}

	// Derived login HMAC hash keys
	keys := deriveLoginKeys(token, appRand, devRand)
	if equal := keys.verifyRemote(devRand, appRand, remoteInfo); !equal {
		return nil, fmt.Errorf("HMAC mismatch — token is wrong or has rotated")
	}

	// Encrypt our info
	ourInfo := keys.ourInfo(appRand, devRand)

	if err = tr.Write(AVDTP, cmdSendInfo); err != nil {
		return nil, fmt.Errorf("write CmdSendInfo: %w", err)
	}

	rdy, err = tr.Wait(AVDTP, loginTimeout)
	if err != nil {
		return nil, fmt.Errorf("wait after CmdSendIfo: %w", err)
	}
	if !slices.Equal(rdy, rcvRdy) {
		return nil, fmt.Errorf("must: %# x, got: %# x", rcvRdy, rdy)
	}

	if err = writeParcel(tr, AVDTP, ourInfo, chSize, delay); err != nil {
		return nil, fmt.Errorf("write parcel to AVDTP: %w", err)
	}
	ok, err = tr.Wait(AVDTP, loginTimeout)
	if err != nil {
		return nil, fmt.Errorf("wait RcvOk: %w", err)
	}
	if !slices.Equal(ok, rcvOk) {
		return nil, fmt.Errorf("expect: %# x, got %# x", rcvOk, ok)
	}

	result, err := tr.Wait(UPNP, loginTimeout)
	if err != nil {
		return nil, fmt.Errorf("wait result: %w", err)
	}
	if !slices.Equal(result, cfmLoginOk) {
		return nil, fmt.Errorf("receive auth code: %# x, must: %# x", result, cfmLoginOk)
	}

	return keys, nil
}

func pump(ctx context.Context,
	tr Link,
	keys *sessionKeys,
	out chan<- Reading,
) error {
	var r reassembler // Once, outside the loop
	for ctx.Err() == nil {
		msg, err := tr.Wait(CMTP, time.Second)
		if errors.Is(err, ErrTimeout) {
			continue // quiet: normal while nobody is on the scale
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("wait CMTP: %w", err)
		}
		reply, full := r.Feed(msg)
		if reply != nil {
			if err := tr.Write(CMTP, reply); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return fmt.Errorf("write reply to CMTP %w", err)
			}
		}
		if full == nil {
			continue
		}

		pt, err := decryptCMTP(keys, full)
		if err != nil {
			return fmt.Errorf("decrypt CMTP %v", err)
		}
		if rd, ok := toReading(parsePayload(pt), time.Now()); ok {
			select {
			case out <- rd:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	return ctx.Err()

}

func receiveMultiframe(tr Link, id ID, d time.Duration) ([]byte, error) {
	first, err := tr.Wait(id, d)
	if err != nil {
		return nil, fmt.Errorf("wait for receive multiframe error: %w", err)
	}
	if len(first) < 6 || !slices.Equal(first[:3], []byte{0x00, 0x00, 0x00}) {
		return nil, fmt.Errorf("unexpected first name: %# x", first)
	}

	expected := uint16(first[4]) | (uint16(first[5]) << 8)

	if err := tr.Write(AVDTP, rcvRdy); err != nil {
		return nil, fmt.Errorf("multiframe write RcvRdy to AVDTP fail: %w", err)
	}

	buf := []byte{}
	for range expected {
		frame, err := tr.Wait(id, d)
		if err != nil {
			return nil, fmt.Errorf("multiframe waite error: %w", err)
		}
		if len(frame) < 2 {
			return nil, fmt.Errorf("frame is shorter than 2 bytes")
		}
		buf = append(buf, frame[2:]...)
	}
	if err = tr.Write(AVDTP, rcvOk); err != nil {
		return nil, fmt.Errorf("multiframe write RcvOk to AVDTP fail: %w", err)
	}

	return buf, nil
}

func writeParcel(tr Link, id ID, data []byte, chunkSize int, delay time.Duration) error {
	for i := 0; i < len(data); i += chunkSize {
		end := min(i+chunkSize, len(data))
		chunk := data[i:end]
		n := i/chunkSize + 1

		// Create 2-byte header
		header := []byte{byte(n & 0xFF), byte((n >> 8) & 0xFF)}
		// Prepend header to chunk
		framed := append(header, chunk...)

		if err := tr.Write(id, framed); err != nil {
			return fmt.Errorf("framed parcel error: %w", err)
		}
		time.Sleep(delay)
	}
	return nil
}
