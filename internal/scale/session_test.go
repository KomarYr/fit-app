package scale

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// recordingLink answers nothing and records every write, so a test can
// prove that a rejected token never touches the wire.
type recordingLink struct {
	writes []ID
}

func (r *recordingLink) Write(id ID, data []byte) error {
	r.writes = append(r.writes, id)
	return nil
}

func (r *recordingLink) Wait(id ID, d time.Duration) ([]byte, error) {
	return nil, ErrTimeout
}

func TestConnectRejectBadTokenBeforeWriting(t *testing.T) {
	link := &recordingLink{}

	_, err := Connect(context.Background(), link, []byte("short"))
	if err == nil {
		t.Fatal("expected an error for a short token")
	}
	if len(link.writes) != 0 {
		t.Fatalf("Connect wrote %v before validating the token", link.writes)
	}
}

func TestConnectRejectWrongToken(t *testing.T) {
	dev := newFakeScale()

	_, err := Connect(context.Background(), dev, slices.Repeat([]byte{2}, 12))
	if err == nil || !strings.Contains(err.Error(), "token is wrong") {
		t.Fatalf("Connect() error =%v, want a rejected token", err)
	}
}

func TestConnectServesReadings(t *testing.T) {
	dev := newFakeScale()
	s, err := Connect(context.Background(), dev, dev.token)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer s.Close()

	dev.sendReading(t, "789,1")
	live := nextReading(t, s)
	if live.Kind != KindLive || live.WeightKg != 78.9 || !live.Stable {
		t.Fatalf("live reading = %+v", live)
	}

	dev.sendReading(t, "0,0,1,789,1,2,1759500000,0,0,0,0,4570,4120")
	final := nextReading(t, s)
	if final.Kind != KindFinal || final.WeightKg != 78.9 || !final.Stable {
		t.Fatalf("final reading = %+v", final)
	}
	if final.ImpedanceOhm != 457 || final.ImpedanceLowOhm != 412 || final.ProfileID != 1 {
		t.Fatalf("final body composition = %+v", final)
	}
	if got := final.At.Unix(); got != 1759500000 {
		t.Fatalf("final timestamp = %d, want 1759500000", got)
	}

	s.Close()
	if err := s.Err(); !errors.Is(err, context.Canceled) {
		t.Fatalf("Err() = %v, want context.Canceled", err)
	}
}

func TestReadingsClosesOnCorruptFrame(t *testing.T) {
	dev := newFakeScale()

	s, err := Connect(context.Background(), dev, dev.token)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	dev.corrupt = true
	dev.sendReading(t, "789,1")

	for range s.Readings() {
	}

	if err := s.Err(); err == nil || !strings.Contains(err.Error(), "decrypt CMTP") {
		t.Fatalf("Err() = %v, want a decrypt error", err)
	}
}

func TestConnectFailsWhenDeviceRejectsWrite(t *testing.T) {
	boom := errors.New("gatt: write rejected")
	dev := newFakeScale()
	dev.failWrite = boom

	_, err := Connect(context.Background(), dev, dev.token)
	if !errors.Is(err, boom) {
		t.Fatalf("Connect() error = %v, want %v", err, boom)
	}
}

func TestCloseEndsReadings(t *testing.T) {
	dev := newFakeScale()
	s, err := Connect(context.Background(), dev, dev.token)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	closed := make(chan struct{})
	go func() {
		for range s.Readings() {
		}
		close(closed)
	}()

	s.Close()

	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Readings did not close after Close")
	}

	if err := s.Err(); !errors.Is(err, context.Canceled) {
		t.Fatalf("Err() = %v, want context.Canceled", err)
	}
}

func nextReading(t *testing.T, s *Session) Reading {
	t.Helper()

	select {
	case rd, ok := <-s.Readings():
		if !ok {
			t.Fatalf("Readings closed early: %v", s.Err())
		}
		return rd
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for a reading")
		return Reading{}
	}
}
