package scale

import (
	"context"
	"time"
)

// loginTimeout bounds each handshake step inside Connect.
const loginTimeout = 5 * time.Second

// A Session is one authenticated connection to a scale.
type Session struct {
	link     Link
	keys     *sessionKeys
	ctx      context.Context
	cancel   context.CancelFunc
	readings chan Reading
	done     chan struct{}
	err      error
}

// Connect authenticates against the scale over link and returns a live
// Session. The handshake is an implementation detail: callers supply the
// the credential, not the steps.
func Connect(ctx context.Context, link Link, token []byte) (*Session, error) {
	keys, err := bleLogin(link, token, loginTimeout)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &Session{
		link:     link,
		keys:     keys,
		ctx:      ctx,
		cancel:   cancel,
		readings: make(chan Reading),
		done:     make(chan struct{}),
	}
	go s.run()
	return s, nil
}

// Close stops the session. It is safe to call more than once.
// No error return: cancelling a context cannot fail, and promising
// one would just force every caller to write `if err := ...` for nothing.
func (s *Session) Close() {
	s.cancel()
}

// Readings returns the session's readings. The channel is closed when the
// session ends, and Err reports why. It is unbuffered: the pump waits for
// the consumer, so range over it or call Close.
func (s *Session) Readings() <-chan Reading {
	return s.readings
}

// Err waits for the session to end and returns the terminal error.
// It returns context.Canceled after Close. Call it after ranging over
// Readings, or after Close.
func (s *Session) Err() error {
	<-s.done
	return s.err
}

// run owns the readings channel. The producer closes it; the consumer
// never does.
func (s *Session) run() {
	defer close(s.done)
	defer close(s.readings)
	s.err = pump(s.ctx, s.link, s.keys, s.readings)
}
