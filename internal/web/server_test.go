package web

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHealthz(t *testing.T) {
	rec := serve(newTestHandler(t, &fakePinger{}, &fakeStore{}), http.MethodGet, "/healthz", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if body := rec.Body.String(); body != "ok\n" {
		t.Fatalf("body = %q, want %q", body, "ok\n")
	}
	if got := rec.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/plain; charset=utf-8", got)
	}
}

func TestHealthzRejectsOtherMethods(t *testing.T) {
	rec := serve(newTestHandler(t, &fakePinger{}, &fakeStore{}), http.MethodPost, "/healthz", "")

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status %d, want: %d", rec.Code, http.StatusMethodNotAllowed)
	}
}

// TestHealthzDoesNotTouchTheDatabase pins the split: liveness must stay green
// while the database is down, or a blip turns into a restart loop.
func TestHealthzDoesNotTouchTheDatabase(t *testing.T) {
	db := &fakePinger{err: errors.New("database is down")}
	rec := serve(newTestHandler(t, db, &fakeStore{}), http.MethodGet, "/healthz", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if db.calls != 0 {
		t.Fatalf("healthz pinged the database %d times, want 0", db.calls)
	}
}

func TestReadyz(t *testing.T) {
	rec := serve(newTestHandler(t, &fakePinger{}, &fakeStore{}), http.MethodGet, "/readyz", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if body := rec.Body.String(); body != "ok\n" {
		t.Fatalf("body = %q, want %q", body, "ok\n")
	}
}

func TestReadyzWhenDatabaseIsDown(t *testing.T) {
	rec := serve(newTestHandler(t, &fakePinger{err: errors.New("boom")}, &fakeStore{}), http.MethodGet, "/readyz", "")

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
	if body := rec.Body.String(); body != "not ready\n" {
		t.Fatalf("body = %q, want %q", body, "not ready\n")
	}
}

func TestCheckinPage(t *testing.T) {
	rec := serve(newTestHandler(t, &fakePinger{}, &fakeStore{}), http.MethodGet, "/checkin", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/html; charset=utf-8", got)
	}
	page := rec.Body.String()
	for _, want := range []string{
		"<title>Check in - Body Composition</title>",
		`<script src="/static/scale-link.js"></script>`,
		`<script src="/static/checkin.js"></script>`,
		`id="token"`,
		`id="save"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q", want)
		}
	}
	if strings.Contains(page, `value="`) {
		t.Error("page must not prefill a token value")
	}
}

func TestStaticAsset(t *testing.T) {
	rec := serve(newTestHandler(t, &fakePinger{}, &fakeStore{}), http.MethodGet, "/static/style.css", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("Cache-Control = %q, want no-cache", got)
	}
	if !strings.Contains(rec.Body.String(), "font-family") {
		t.Fatal("style.css body does not look like the stylesheet")
	}
}

func TestStaticWASMContentType(t *testing.T) {
	fsys := fstest.MapFS{
		"templates/checkin.html": &fstest.MapFile{Data: []byte(`{{define "checkin"}}ok{{end}}`)},
		"static/s400.wasm":       &fstest.MapFile{Data: []byte{0x00, 0x61, 0x73, 0x6d}},
	}
	handler, err := New(&fakePinger{}, &fakeStore{}, fsys)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	rec := serve(handler, http.MethodGet, "/static/s400.wasm", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/wasm" {
		t.Fatalf("Content-Type = %q, want application/wasm", got)
	}
	if got := rec.Body.Bytes(); string(got) != "\x00asm" {
		t.Fatalf("body = %q, want wasm header", got)
	}
}

func TestNewFailsOnBadTemplates(t *testing.T) {
	fsys := fstest.MapFS{
		"templates/broken.html": &fstest.MapFile{Data: []byte(`{{define "broken"}}{{if}}`)},
		"static/style.css":      &fstest.MapFile{Data: []byte(`body{}`)},
	}
	if _, err := New(&fakePinger{}, &fakeStore{}, fsys); err == nil {
		t.Fatal("New() error = nil, want template parse error")
	}
}
