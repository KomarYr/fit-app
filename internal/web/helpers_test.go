package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
	assets "github.com/KomarYr/fit-app/web"
)

type fakePinger struct {
	err   error
	calls int
}

type fakeStore struct {
	saved        body.Snapshot
	calls        int
	err          error
	nextID       int64
	profile      body.Profile
	profileErr   error
	profileCalls int

	snapshots      []body.Snapshot
	snapshotsErr   error
	snapshotsCalls int
	lastLimit      int

	savedProfile     body.Profile
	saveProfileCalls int
	saveProfileErr   error

	tapes         map[string]body.TapeMeasurement
	tapeCalls     int
	tapeErr       error
	savedTape     body.TapeMeasurement
	saveTapeCalls int
	saveTapeErr   error
	nextTapeID    int64
}

func (f *fakePinger) Ping(context.Context) error {
	f.calls++
	return f.err
}

func newTestHandler(t *testing.T, db pinger, store body.Store) http.Handler {
	t.Helper()
	handler, err := New(db, store, assets.Files)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return handler
}

func serve(handler http.Handler, method, target, body string) *httptest.ResponseRecorder {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, target, nil)
	} else {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func serveForm(handler http.Handler, method, target, form string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func (f *fakeStore) Profile(context.Context) (body.Profile, error) {
	f.profileCalls++
	if f.profileErr != nil {
		return body.Profile{}, f.profileErr
	}
	if f.profile.Sex == "" {
		return body.Profile{}, body.ErrProfileNotFound
	}
	return f.profile, nil
}

func (f *fakeStore) Save(_ context.Context, s body.Snapshot) (body.Snapshot, error) {
	f.calls++
	if f.err != nil {
		return body.Snapshot{}, f.err
	}
	f.saved = s
	if f.nextID == 0 {
		f.nextID = 1
	}
	s.ID = f.nextID
	return s, nil
}

func (f *fakeStore) Snapshots(_ context.Context, limit int) ([]body.Snapshot, error) {
	f.snapshotsCalls++
	f.lastLimit = limit
	if f.snapshotsErr != nil {
		return nil, f.snapshotsErr
	}
	if limit < len(f.snapshots) {
		return f.snapshots[:limit], nil
	}
	return f.snapshots, nil
}

func (f *fakeStore) SaveProfile(_ context.Context, p body.Profile) error {
	f.saveProfileCalls++
	if f.saveProfileErr != nil {
		return f.saveProfileErr
	}
	f.savedProfile = p
	f.profile = p
	return nil
}

func (f *fakeStore) Tape(_ context.Context, weekStart time.Time) (body.TapeMeasurement, error) {
	f.tapeCalls++
	if f.tapeErr != nil {
		return body.TapeMeasurement{}, f.tapeErr
	}
	if tape, ok := f.tapes[weekStart.Format("2006-01-02")]; ok {
		return tape, nil
	}
	return body.TapeMeasurement{}, body.ErrTapeNotFound
}

func (f *fakeStore) SaveTape(_ context.Context, tape body.TapeMeasurement) (body.TapeMeasurement, error) {
	f.saveTapeCalls++
	if f.saveTapeErr != nil {
		return body.TapeMeasurement{}, f.saveTapeErr
	}
	f.savedTape = tape
	if f.tapes == nil {
		f.tapes = make(map[string]body.TapeMeasurement)
	}
	key := tape.WeekStart.Format("2006-01-02")
	if existing, ok := f.tapes[key]; ok {
		tape.ID = existing.ID
		tape.CreatedAt = existing.CreatedAt
	} else {
		if f.nextTapeID == 0 {
			f.nextTapeID = 1
		} else {
			f.nextTapeID++
		}
		tape.ID = f.nextTapeID
	}
	tape.UpdatedAt = time.Now().UTC()
	f.tapes[key] = tape
	return tape, nil
}
