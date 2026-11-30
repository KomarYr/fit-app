//go:build js && wasm

package main

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/KomarYr/fit-app/internal/scale"
)

type wasmLink struct {
	write js.Value // JS: (id, Uint8Array) => Promise
	inbox map[scale.ID]chan []byte
}

func toGo(v js.Value) []byte { // JS Uint8Array -> []byte
	b := make([]byte, v.Get("length").Int())
	js.CopyBytesToGo(b, v)
	return b
}

func toJS(b []byte) js.Value { // []byte -> JS Uint8Array
	u := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(u, b)
	return u
}

// Await blocks the CALLING GOROUTINE (never a js.FuncOf handler) until the promise settles.
func await(p js.Value) error {
	done := make(chan error, 1)
	ok := js.FuncOf(func(this js.Value, args []js.Value) any { done <- nil; return nil })
	bad := js.FuncOf(func(this js.Value, args []js.Value) any {
		done <- errors.New(args[0].Get("message").String())
		return nil
	})
	defer ok.Release()
	defer bad.Release()
	p.Call("then", ok, bad)
	return <-done
}

func (t *wasmLink) Write(id scale.ID, data []byte) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("js write: %v", r)
		}
	}()
	return await(t.write.Invoke(string(id), toJS(data)))
}

func (t *wasmLink) Wait(id scale.ID, d time.Duration) ([]byte, error) {
	box, ok := t.inbox[id]
	if !ok {
		return nil, fmt.Errorf("no inbox for %s (not subscribed)", id)
	}
	select {
	case m := <-box:
		return m, nil
	case <-time.After(d):
		return nil, fmt.Errorf("%w waiting on %s", scale.ErrTimeout, id)
	}
}

func NewLink(write js.Value) *wasmLink {
	t := &wasmLink{write: write, inbox: map[scale.ID]chan []byte{}}
	for _, id := range []scale.ID{scale.UPNP, scale.AVDTP, scale.CMTP} {
		t.inbox[id] = make(chan []byte, 32)
	}
	return t
}

// Wrapper to give recover() for exported functions
func safe(f func(args []js.Value) any) js.Func {
	return js.FuncOf(func(this js.Value, args []js.Value) (ret any) {
		defer func() {
			if r := recover(); r != nil {
				ret = map[string]any{"ok": false, "error": fmt.Sprint(r)}
			}
		}()
		return f(args)
	})
}

var (
	link    *wasmLink
	cancel  context.CancelFunc
	running atomic.Bool
)

func start(args []js.Value) any {
	// args: [0] writeFn, [1] token Uint8Array, [2] onEvent, [3] onStatus
	if len(args) != 4 {
		return map[string]any{"ok": false, "error": fmt.Sprintf("length of args is %d, must be 4", len(args))}
	}
	if !running.CompareAndSwap(false, true) {
		return map[string]any{"ok": false, "status": "already running"}
	}

	token, onEvent, onStatus := toGo(args[1]), args[2], args[3]
	link = NewLink(args[0])
	ctx, c := context.WithCancel(context.Background())
	cancel = c

	go func() { // never block in the handler: run the protocol in a goroutine
		defer running.Store(false)
		defer func() {
			if r := recover(); r != nil {
				onStatus.Invoke(fmt.Sprintf("panic: %v", r))
			}
		}()
		session, err := scale.Connect(ctx, link, token)
		if err != nil {
			onStatus.Invoke("error: " + err.Error())
			return
		}
		defer session.Close()
		onStatus.Invoke("login ok")

		for rd := range session.Readings() {
			onEvent.Invoke(eventToMap(rd))
		}
		switch err := session.Err(); {
		case err == nil, errors.Is(err, context.Canceled):
			onStatus.Invoke("stopped")
		default:
			onStatus.Invoke("error pump: " + err.Error())
		}
	}()

	return true
}

// kindString keeps the JS-side event contract stable ("live"/"final")
// now that the library speaks in Reading.
func kindString(k scale.Kind) string {
	if k == scale.KindFinal {
		return "final"
	}
	return "live"
}

func eventToMap(rd scale.Reading) map[string]any {
	return map[string]any{"type": kindString(rd.Kind), "weightKg": rd.WeightKg, "stable": rd.Stable,
		"impOhm": rd.ImpedanceOhm, "impLowOhm": rd.ImpedanceLowOhm, "profileID": rd.ProfileID,
		"timestamp": rd.At.Unix(),
	}
}

func notify(args []js.Value) any {
	if link == nil {
		return nil
	}
	id := scale.ID(args[0].String())
	if box, ok := link.inbox[id]; ok {
		select {
		case box <- toGo(args[1]):
		default:
		}
	}
	return nil
}

func stop(args []js.Value) any {
	if cancel != nil {
		cancel()
	}
	return nil
}

func main() {
	js.Global().Set("s400", map[string]any{
		"start":  safe(start),
		"notify": safe(notify),
		"stop":   safe(stop),
	})
	select {} // keep program alive for later calls
}
