package scale

import (
	"context"
	"errors"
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

// silentLink times out forever, so the pump loops until its context ends.
type silentLink struct{}

func (silentLink) Write(ID, []byte) error { return nil }
func (silentLink) Wait(ID, time.Duration) ([]byte, error) {
	time.Sleep(time.Millisecond)
	return nil, ErrTimeout
}

// failingLink breaks the first CMTP wait.
type failingLink struct{ err error }

func (failingLink) Write(ID, []byte) error                   { return nil }
func (f failingLink) Wait(ID, time.Duration) ([]byte, error) { return nil, f.err }

func newTestSession(link Link) *Session {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{
		link:     link,
		keys:     &sessionKeys{},
		ctx:      ctx,
		cancel:   cancel,
		readings: make(chan Reading),
		done:     make(chan struct{}),
	}
	go s.run()
	return s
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

func TestReadingsClosesWithPumpError(t *testing.T) {
	boom := errors.New("boom")
	s := newTestSession(failingLink{err: boom})

	for range s.Readings() {
	}

	if err := s.Err(); !errors.Is(err, boom) {
		t.Fatalf("Err() = %v, want %v", err, boom)
	}
}

func TestCloseEndsReadings(t *testing.T) {
	s := newTestSession(silentLink{})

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
