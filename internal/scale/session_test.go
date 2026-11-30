package scale

import (
	"context"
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
