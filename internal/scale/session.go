package scale

import (
	"context"
	"time"
)

// loginTimeout bounds each handshake step inside Connect.
const loginTimeout = 5 * time.Second

// A Session is one authenticated connection to a scale.
type Session struct {
	link   Link
	keys   *sessionKeys
	ctx    context.Context
	cancel context.CancelFunc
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
	return &Session{link: link, keys: keys, ctx: ctx, cancel: cancel}, nil
}

// Close stops the session. It is safe to call more than once.
// No error return: cancelling a context cannot fail, and promising
// one would just force every caller to write `if err := ...` for nothing.
func (s *Session) Close() {
	s.cancel()
}

// Stream delivers every reading to onEvent until the session's context
// is cancelled, then returns the context error.
// Stream is transitional: it exists so the WASM entry point can keep
// working while the public surface settles. It will be replaced by
// Readings, which does not require a callback.
func (s *Session) Stream(onEvent func(Reading)) error {
	return pump(s.ctx, s.link, s.keys, onEvent)
}
