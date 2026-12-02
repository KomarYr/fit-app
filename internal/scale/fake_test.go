package scale

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

type fakeMode int

const (
	fakeIdle fakeMode = iota
	fakeParcel
)

// fakeScale is a scale on the other end of a Link. It answers the login
// handshake by reacting to the app's writes and serves encrypted CMTP
// frames on demand, so tests can drive Connect end-to-end.
//
// It models the device, not the session: the keys are derived from the
// appRand the app sends, so a wrong token fails at the same HMAC check a
// real scale would fail.
type fakeScale struct {
	token       []byte
	mu          sync.Mutex
	inbox       map[ID]chan []byte
	mode        fakeMode
	parcel      []byte
	wantFrames  int
	appRand     []byte
	devRand     []byte
	keys        *sessionKeys
	multiframe  [][]byte
	avdtpFrames [][]byte
	cmtpFrames  [][]byte
	cmtpDone    chan struct{}
	iter        int
	failWrite   error // the device refuses writes
	corrupt     bool  // tamper with the next reading
}

func newFakeScale() *fakeScale {
	fs := &fakeScale{
		token:   slices.Repeat([]byte{0x01}, 12),
		devRand: slices.Repeat([]byte{0x20}, 16),
		inbox:   make(map[ID]chan []byte),
	}
	for _, id := range []ID{UPNP, AVDTP, CMTP} {
		fs.inbox[id] = make(chan []byte, 16)
	}
	return fs
}

// Write reacts to one app write. It only queues notifications; it never
// waits for the app to read one. A Write that blocked on a read would
// deadlock the handshake, because the next read is made by the same app.
func (fs *fakeScale) Write(id ID, data []byte) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	if fs.failWrite != nil {
		return fs.failWrite
	}

	switch id {
	case UPNP:
		if slices.Equal(data, cmdLogin) {
			return nil
		}
	case AVDTP:
		return fs.writeAVDTP(data)
	case CMTP:
		return fs.writeCMTP(data)
	}
	return fmt.Errorf("fake scale: %s write %x", id, data)
}

func (fs *fakeScale) Wait(id ID, d time.Duration) ([]byte, error) {
	fs.mu.Lock()
	box := fs.inbox[id]
	fs.mu.Unlock()

	// Answer quickly even when the caller asked for a full second: a test
	// that closes a quiet pump should not have to wait out the timeout.
	timer := time.NewTimer(min(d, time.Millisecond))
	defer timer.Stop()

	select {
	case data := <-box:
		return data, nil
	case <-timer.C:
		return nil, ErrTimeout
	}
}

func (fs *fakeScale) writeAVDTP(data []byte) error {
	switch {
	case slices.Equal(data, cmdSendKey): // appRand comes next
		fs.startParcel(1)
		fs.send(AVDTP, rcvRdy)
		return nil
	case slices.Equal(data, cmdSendInfo): // ourInfo comes next
		fs.startParcel(2)
		fs.send(AVDTP, rcvRdy)
		return nil
	case fs.mode == fakeParcel:
		return fs.receiveParcel(data)
	case slices.Equal(data, rcvRdy):
		fs.send(AVDTP, numbered(fs.avdtpFrames)...)
		fs.avdtpFrames = nil
		return nil
	case slices.Equal(data, rcvOk):
		fs.nextMultiframe()
		return nil
	}
	return fmt.Errorf("fake scale: unexpected AVDTP write %x", data)
}

func (fs *fakeScale) startParcel(frames int) {
	fs.mode = fakeParcel
	fs.parcel = nil
	fs.wantFrames = frames
}

func (fs *fakeScale) receiveParcel(data []byte) error {
	if len(data) < 2 || data[1] != 0 {
		return fmt.Errorf("fake scale: bad parcel frame %x", data)
	}
	fs.parcel = append(fs.parcel, data[2:]...)
	if int(data[0]) < fs.wantFrames {
		return nil
	}

	fs.mode = fakeIdle
	parcel := fs.parcel
	fs.parcel = nil

	if fs.wantFrames == 1 { // appRand
		if len(parcel) != 16 {
			return fmt.Errorf("fake scale: appRand is %d, want 16", len(parcel))
		}
		fs.appRand = parcel
		fs.keys = deriveLoginKeys(fs.token, fs.appRand, fs.devRand)
		fs.queueMultiframe(fs.devRand)
		fs.queueMultiframe(
			hmacSHA256(fs.keys.DevKey, slices.Concat(fs.devRand, fs.appRand)),
		)
		fs.send(AVDTP, rcvOk)
		fs.nextMultiframe()
		return nil
	}

	// ourInfo: the app must prove it derived the same keys.
	want := hmacSHA256(fs.keys.AppKey, slices.Concat(fs.appRand, fs.devRand))
	if !slices.Equal(parcel, want) {
		return fmt.Errorf("fake scale: app info HMAC mismatch")
	}
	fs.send(AVDTP, rcvOk)
	fs.send(UPNP, cfmLoginOk)
	return nil
}

func (fs *fakeScale) queueMultiframe(msg []byte) {
	fs.multiframe = append(fs.multiframe, slices.Clone(msg))
}

// nextMultiframe announces the next queued message. The app answers with
// RcvRdy, which releases the frames.
func (fs *fakeScale) nextMultiframe() {
	if len(fs.multiframe) == 0 {
		return
	}
	msg := fs.multiframe[0]
	fs.multiframe = fs.multiframe[1:]
	fs.avdtpFrames = chunk(msg, chSize)
	fs.send(AVDTP, multiframeHeader(len(fs.avdtpFrames)))
}

func (fs *fakeScale) writeCMTP(data []byte) error {
	switch {
	case slices.Equal(data, rcvRdy):
		fs.send(CMTP, numbered(fs.cmtpFrames)...)
		fs.cmtpFrames = nil
		return nil
	case slices.Equal(data, rcvOk):
		if fs.cmtpDone != nil {
			close(fs.cmtpDone)
			fs.cmtpDone = nil
		}
		return nil
	}
	return fmt.Errorf("fake scale: unexpected CMTP write %x", data)
}

// sendReading encrypts one payload as the device would and drives the
// CMTP header/frames/RcvOk exchange. It returns once the app has
// acknowledged the last frame, so the caller can receive the Reading
// without racing the pump.
func (fs *fakeScale) sendReading(t *testing.T, csv string) {
	t.Helper()

	fs.mu.Lock()
	plaintext := append(slices.Clone(fakePayloadHeader), csv...)
	wire, err := encryptForApp(fs.keys, fs.iter, plaintext)
	if err != nil {
		fs.mu.Unlock()
		t.Fatalf("fake scale: encrypt reading: %v", err)
	}
	fs.iter++
	if fs.corrupt {
		wire[len(wire)-1] ^= 0xff // break the tag, not the length
	}

	frames := chunk(wire, chSize)
	done := make(chan struct{})
	fs.cmtpFrames = frames
	fs.cmtpDone = done
	fs.send(CMTP, multiframeHeader(len(frames)))
	fs.mu.Unlock()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatalf("fake scale: reading was not acknowledged")
	}
}

func (fs *fakeScale) send(id ID, msgs ...[]byte) {
	for _, msg := range msgs {
		fs.inbox[id] <- slices.Clone(msg)
	}
}

// encryptForApp seals a device → app frame. encryptForDevice uses the
// AppKey and AppIv, so the device's key and IV go in those fields.
func encryptForApp(keys *sessionKeys, iter int, plaintext []byte) ([]byte, error) {
	return encryptForDevice(
		sessionKeys{AppKey: keys.DevKey, AppIv: keys.DevIv},
		iter,
		plaintext,
	)
}

// numbered prepends the 2-byte frame number header: NN 00 <payload>.
func numbered(frames [][]byte) [][]byte {
	out := make([][]byte, len(frames))
	for i, frame := range frames {
		out[i] = append([]byte{byte(i + 1), 0}, frame...)
	}
	return out
}

func chunk(data []byte, size int) [][]byte {
	var out [][]byte
	for len(data) > 0 {
		n := min(size, len(data))
		out = append(out, data[:n])
		data = data[n:]
	}
	return out
}

// multiframeHeader is the 6-byte header the device sends before N frames.
func multiframeHeader(frames int) []byte {
	return []byte{0x00, 0x00, 0x00, 0x00, byte(frames), byte(frames >> 8)}
}

// fakePayloadHeader is the fixed prefix before the ASCII CSV. The parser
// keys off the 0xa0 separator and reads the fields after it.
var fakePayloadHeader = []byte{
	0x0a, 0x20, 0x01, 0x00, 0x07, 0x08, 0x01,
	0x00, 0x01, 0x01, 0x00, 0x00, 0xa0,
}
