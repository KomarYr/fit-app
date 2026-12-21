package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
	assets "github.com/KomarYr/fit-app/web"
)

type fakePinger struct {
	err   error
	calls int
}

func (f *fakePinger) Ping(context.Context) error {
	f.calls++
	return f.err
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

	savedProfile      body.Profile
	savedProfileCalls int
	saveProfileErr    error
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
	f.savedProfileCalls++
	if f.saveProfileErr != nil {
		return f.saveProfileErr
	}
	f.savedProfile = p
	f.profile = p
	return nil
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

func TestRootRedirectsToCheckin(t *testing.T) {
	rec := serve(newTestHandler(t, &fakePinger{}, &fakeStore{}), http.MethodGet, "/", "")

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/checkin" {
		t.Fatalf("Location = %q, want /checkin", loc)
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

func TestSaveSnapshot(t *testing.T) {
	store := &fakeStore{
		nextID: 7,
		profile: body.Profile{
			Sex:       body.Male,
			BirthDate: time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
			HeightCm:  175,
		},
	}
	handler := newTestHandler(t, &fakePinger{}, store)
	bodyJSON := `{"taken_at":"2026-12-17T12:00:00Z","weight_kg":84.3,"impedance_ohm":512.4,"impedance_low_ohm":498.1,"scale_profile_id":3}`

	rec := serve(handler, http.MethodPost, "/snapshots", bodyJSON)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if store.calls != 1 {
		t.Fatalf("store called %d times, want 1", store.calls)
	}
	if store.profileCalls != 1 {
		t.Fatalf("profile store called %d times, want 1", store.profileCalls)
	}
	wantTime := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	if !store.saved.TakenAt.Equal(wantTime) {
		t.Errorf("saved TakenAt = %v, want %v", store.saved.TakenAt, wantTime)
	}
	if store.saved.WeightKg != 84.3 {
		t.Errorf("saved WeightKg = %v, want 84.3", store.saved.WeightKg)
	}
	if store.saved.ImpedanceOhm != 512.4 || store.saved.ImpedanceLowOhm != 498.1 {
		t.Errorf("saved impedance = %v / %v, want 512.4 / 498.1", store.saved.ImpedanceOhm, store.saved.ImpedanceLowOhm)
	}
	if store.saved.ScaleProfileID != 3 {
		t.Errorf("saved ScaleProfileID = %d, want 3", store.saved.ScaleProfileID)
	}
	wantComposition, err := body.Compute(84.3, 512.4, body.UserProfile{
		Sex:      body.Male,
		AgeYears: 36,
		HeightCm: 175,
	})
	if err != nil {
		t.Fatalf("Compute() error = %v", err)
	}
	if store.saved.Composition == nil {
		t.Fatal("saved Composition = nil, want an estimate")
	}
	if *store.saved.Composition != wantComposition {
		t.Errorf("saved Composition = %+v, want %+v", *store.saved.Composition, wantComposition)
	}
	if store.saved.FormulaVersion != body.FormulaVersion {
		t.Errorf("saved FormulaVersion = %q, want %q", store.saved.FormulaVersion, body.FormulaVersion)
	}

	var got snapshotResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.ID != 7 || got.WeightKg != 84.3 || got.ScaleProfileID != 3 {
		t.Errorf("response = %+v, want id 7 weight 84.3 profile 3", got)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

func TestSaveSnapshotRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"malformed JSON", `{"weight_kg":`},
		{"unknown field", `{"taken_at":"2026-12-17T12:00:00Z","weight_kg":80,"extra":1}`},
		{"missing taken_at", `{"weight_kg":80}`},
		{"zero weight", `{"taken_at":"2026-12-17T12:00:00Z","weight_kg":0}`},
		{"weight over 500", `{"taken_at":"2026-12-17T12:00:00Z","weight_kg":500.1}`},
		{"negative impedance", `{"taken_at":"2026-12-17T12:00:00Z","weight_kg":80,"impedance_ohm":-1}`},
		{"high impedance over 5000", `{"taken_at":"2026-12-17T12:00:00Z","weight_kg":80,"impedance_low_ohm":5001}`},
		{"profile over 8", `{"taken_at":"2026-12-17T12:00:00Z","weight_kg":80,"scale_profile_id":9}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/snapshots", tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			if store.calls != 0 {
				t.Fatalf("store called %d times, want 0", store.calls)
			}
		})
	}
}

func TestSaveSnapshotStoreFailure(t *testing.T) {
	store := &fakeStore{err: errors.New("database exploded")}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/snapshots",
		`{"taken_at":"2026-12-17T12:00:00Z","weight_kg":80}`)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if strings.Contains(rec.Body.String(), "database exploded") {
		t.Fatalf("response leaks store error: %q", rec.Body.String())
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

func TestSaveSnapshotWithoutEstimate(t *testing.T) {
	profile := body.Profile{
		Sex:       body.Male,
		BirthDate: time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
		HeightCm:  175,
	}
	unspecified := profile
	unspecified.Sex = body.Unspecified

	tests := []struct {
		name    string
		profile *body.Profile
		body    string
	}{
		{
			name: "no profile yet",
			body: `{"taken_at":"2026-12-17T12:00:00Z","weight_kg":84.3,"impedance_ohm":512.4,"scale_profile_id":3}`,
		},
		{
			name:    "unspecified profile sex",
			profile: &unspecified,
			body:    `{"taken_at":"2026-12-17T12:00:00Z","weight_kg":84.3,"impedance_ohm":512.4,"scale_profile_id":3}`,
		},
		{
			name:    "manual entry has no impedance",
			profile: &profile,
			body:    `{"taken_at":"2026-12-17T12:00:00Z","weight_kg":84.3}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			if tc.profile != nil {
				store.profile = *tc.profile
			}
			rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/snapshots", tc.body)
			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusCreated, rec.Body.String())
			}
			if store.saved.Composition != nil || store.saved.FormulaVersion != "" {
				t.Errorf("saved composition/version = %v/%q, want nil/empty", store.saved.Composition, store.saved.FormulaVersion)
			}
		})
	}
}

func TestSaveSnapshotProfileFailure(t *testing.T) {
	store := &fakeStore{profileErr: errors.New("profile query failed")}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/snapshots",
		`{"taken_at":"2026-12-17T12:00:00Z","weight_kg":84.3,"impedance_ohm":512.4}`)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if store.calls != 0 {
		t.Fatalf("Save called %d times, want 0", store.calls)
	}
	if strings.Contains(rec.Body.String(), "profile query failed") {
		t.Fatalf("response leaks profile error: %q", rec.Body.String())
	}
}
