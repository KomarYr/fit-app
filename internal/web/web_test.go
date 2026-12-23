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

	savedProfile     body.Profile
	saveProfileCalls int
	saveProfileErr   error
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

func TestDashboardEmpty(t *testing.T) {
	store := &fakeStore{}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/html; charset=utf-8", ct)
	}
	page := rec.Body.String()
	for _, want := range []string{
		"<title>Dashboard - Body Composition</title>",
		"No profile set up yet.",
		`href="/settings"`,
		"No snapshots saved yet.",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q", want)
		}
	}
	if store.snapshotsCalls != 1 {
		t.Fatalf("Snapshots called %d times, want 1", store.snapshotsCalls)
	}
	if store.lastLimit != recentLimit {
		t.Fatalf("Snapshots limit = %d, want %d", store.lastLimit, recentLimit)
	}
	if store.profileCalls != 1 {
		t.Fatalf("Profile called %d times, want 1", store.profileCalls)
	}
}

func TestDashboardShowsLatestAndHistory(t *testing.T) {
	composition := body.BodyComposition{
		BMI:          27.5,
		FatPercent:   28,
		WaterPercent: 51.2,
		MuscleMass:   61.23,
		BoneMass:     3.45,
		VisceralFat:  8.5,
		BMR:          1789,
		MetabolicAge: 40,
		BodyTypeName: "overweight",
	}
	store := &fakeStore{
		profile: body.Profile{
			Sex:       body.Male,
			BirthDate: time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
			HeightCm:  175,
		},
		snapshots: []body.Snapshot{
			{
				ID:             2,
				TakenAt:        time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC),
				WeightKg:       84.3,
				Composition:    &composition,
				FormulaVersion: body.FormulaVersion,
			},
			{
				ID:       1,
				TakenAt:  time.Date(2026, time.December, 17, 9, 30, 0, 0, time.UTC),
				WeightKg: 83.9,
			},
		},
	}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	page := rec.Body.String()
	for _, want := range []string{
		"Latest snapshot",
		"2026-12-18 12:00 UTC",
		"84.3",
		"Body fat (estimate)",
		"28.0%",
		"51.2%",
		"61.23 kg",
		"3.45 kg",
		"1789 kcal/day",
		"40 years",
		"overweight",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q", want)
		}
	}
	if !strings.Contains(page, body.FormulaVersion) {
		t.Errorf("page missing formula version %q", body.FormulaVersion)
	}
	if !strings.Contains(page, "2026-12-17 09:30") {
		t.Error("page missing older snapshot row")
	}
	if !strings.Contains(page, "no estimate") {
		t.Error("page missing no-estimate history row")
	}
	if strings.Contains(page, "No profile set up yet.") {
		t.Error("page shows setup warning for an existing profile")
	}
}

func TestDashboardSnapshotsFailure(t *testing.T) {
	store := &fakeStore{snapshotsErr: errors.New("snapshot query exploded")}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if strings.Contains(rec.Body.String(), "snapshot query exploded") {
		t.Fatalf("response leaks store error: %q", rec.Body.String())
	}
	if store.profileCalls != 0 {
		t.Fatalf("Profile called %d times after snapshots failed, want 0", store.profileCalls)
	}
}

func TestDashboardProfileFailure(t *testing.T) {
	store := &fakeStore{profileErr: errors.New("profile query exploded")}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if strings.Contains(rec.Body.String(), "profile query exploded") {
		t.Fatalf("response leaks store error: %q", rec.Body.String())
	}
}

func TestSettingsPageEmpty(t *testing.T) {
	store := &fakeStore{}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/settings", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	page := rec.Body.String()
	for _, want := range []string{
		"<title>Settings - Body Composition</title>",
		`<form method="post" action="/settings">`,
		`name="sex"`,
		`name="birth_date"`,
		`name="height_cm"`,
		`name="goal_direction"`,
		`name="goal_weight_kg"`,
		`value="maintain" selected`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q", want)
		}
	}
	if strings.Contains(page, "Profile saved.") {
		t.Error("empty settings page shows the saved notice")
	}
	if store.profileCalls != 1 {
		t.Fatalf("Profile called %d times, want 1", store.profileCalls)
	}
}

func TestSettingsPagePrefilled(t *testing.T) {
	goal := 64.5
	store := &fakeStore{profile: body.Profile{
		Sex:           body.Female,
		BirthDate:     time.Date(1992, time.February, 2, 0, 0, 0, 0, time.UTC),
		HeightCm:      165,
		GoalDirection: "lose",
		GoalWeightKg:  &goal,
	}}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/settings?saved=1", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	page := rec.Body.String()
	for _, want := range []string{
		"Profile saved.",
		`value="1992-02-02"`,
		`value="165"`,
		`value="64.5"`,
		`value="female" selected`,
		`value="lose" selected`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q", want)
		}
	}
}

func TestSaveSettings(t *testing.T) {
	goal := 64.5
	tests := []struct {
		name       string
		form       string
		wantSex    body.Sex
		wantBirth  time.Time
		wantHeight int
		wantDir    string
		wantGoal   *float64
	}{
		{
			name:       "with goal weight",
			form:       "sex=female&birth_date=1992-02-02&height_cm=165&goal_direction=lose&goal_weight_kg=64.5",
			wantSex:    body.Female,
			wantBirth:  time.Date(1992, time.February, 2, 0, 0, 0, 0, time.UTC),
			wantHeight: 165,
			wantDir:    "lose",
			wantGoal:   &goal,
		},
		{
			name:       "without goal weight",
			form:       "sex=x&birth_date=1990-01-01&height_cm=175&goal_direction=maintain&goal_weight_kg=",
			wantSex:    body.Unspecified,
			wantBirth:  time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
			wantHeight: 175,
			wantDir:    "maintain",
			wantGoal:   nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/settings", tc.form)

			if rec.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusSeeOther, rec.Body.String())
			}
			if loc := rec.Header().Get("Location"); loc != "/settings?saved=1" {
				t.Fatalf("Location = %q, want /settings?saved=1", loc)
			}
			if store.saveProfileCalls != 1 {
				t.Fatalf("SaveProfile called %d times, want 1", store.saveProfileCalls)
			}
			if store.calls != 0 {
				t.Fatalf("Save snapshot called %d times, want 0", store.calls)
			}
			got := store.savedProfile
			if got.Sex != tc.wantSex {
				t.Errorf("Sex = %q, want %q", got.Sex, tc.wantSex)
			}
			if !got.BirthDate.Equal(tc.wantBirth) {
				t.Errorf("BirthDate = %v, want %v", got.BirthDate, tc.wantBirth)
			}
			if got.HeightCm != tc.wantHeight {
				t.Errorf("HeightCm = %d, want %d", got.HeightCm, tc.wantHeight)
			}
			if got.GoalDirection != tc.wantDir {
				t.Errorf("GoalDirection = %q, want %q", got.GoalDirection, tc.wantDir)
			}
			if tc.wantGoal == nil {
				if got.GoalWeightKg != nil {
					t.Errorf("GoalWeightKg = %v, want nil", *got.GoalWeightKg)
				}
			} else if got.GoalWeightKg == nil || *got.GoalWeightKg != *tc.wantGoal {
				t.Errorf("GoalWeightKg = %v, want %v", got.GoalWeightKg, *tc.wantGoal)
			}
		})
	}
}

func TestSaveSettingsRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name     string
		form     string
		wantMsg  string
		wantKept string
	}{
		{
			name:    "bad sex",
			form:    "sex=robot&birth_date=1990-01-01&height_cm=175&goal_direction=maintain",
			wantMsg: "sex must be",
		},
		{
			name:    "missing birth date",
			form:    "sex=male&height_cm=175&goal_direction=maintain",
			wantMsg: "birth_date must be a date",
		},
		{
			name:    "invalid birth date",
			form:    "sex=male&birth_date=17/12/2026&height_cm=175&goal_direction=maintain",
			wantMsg: "birth_date must be a date",
		},
		{
			name:    "future birth date",
			form:    "sex=male&birth_date=2999-01-01&height_cm=175&goal_direction=maintain",
			wantMsg: "age between 0 and 120",
		},
		{
			name:    "birth date too old",
			form:    "sex=male&birth_date=1800-01-01&height_cm=175&goal_direction=maintain",
			wantMsg: "age between 0 and 120",
		},
		{
			name:     "non-numeric height",
			form:     "sex=male&birth_date=1990-01-01&height_cm=tall&goal_direction=maintain",
			wantMsg:  "height_cm must be",
			wantKept: `value="tall"`,
		},
		{
			name:     "height too low",
			form:     "sex=male&birth_date=1990-01-01&height_cm=29&goal_direction=maintain",
			wantMsg:  "height_cm must be",
			wantKept: `value="29"`,
		},
		{
			name:     "height too high",
			form:     "sex=male&birth_date=1990-01-01&height_cm=251&goal_direction=maintain",
			wantMsg:  "height_cm must be",
			wantKept: `value="251"`,
		},
		{
			name:    "bad goal direction",
			form:    "sex=male&birth_date=1990-01-01&height_cm=175&goal_direction=bulk",
			wantMsg: "goal_direction must be",
		},
		{
			name:     "non-numeric goal weight",
			form:     "sex=male&birth_date=1990-01-01&height_cm=175&goal_direction=maintain&goal_weight_kg=heavy",
			wantMsg:  "goal_weight_kg must be",
			wantKept: `value="heavy"`,
		},
		{
			name:     "zero goal weight",
			form:     "sex=male&birth_date=1990-01-01&height_cm=175&goal_direction=maintain&goal_weight_kg=0",
			wantMsg:  "goal_weight_kg must be",
			wantKept: `value="0"`,
		},
		{
			name:     "goal weight too high",
			form:     "sex=male&birth_date=1990-01-01&height_cm=175&goal_direction=maintain&goal_weight_kg=500.1",
			wantMsg:  "goal_weight_kg must be",
			wantKept: `value="500.1"`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/settings", tc.form)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			if store.saveProfileCalls != 0 {
				t.Fatalf("SaveProfile called %d times, want 0", store.saveProfileCalls)
			}
			page := rec.Body.String()
			if !strings.Contains(page, tc.wantMsg) {
				t.Errorf("page missing error %q", tc.wantMsg)
			}
			if tc.wantKept != "" && !strings.Contains(page, tc.wantKept) {
				t.Errorf("page did not keep entered value %q", tc.wantKept)
			}
		})
	}
}

func TestSaveSettingsStoreFailure(t *testing.T) {
	store := &fakeStore{saveProfileErr: errors.New("database exploded")}
	rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/settings",
		"sex=male&birth_date=1990-01-01&height_cm=175&goal_direction=maintain")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if store.saveProfileCalls != 1 {
		t.Fatalf("SaveProfile called %d times, want 1", store.saveProfileCalls)
	}
	if strings.Contains(rec.Body.String(), "database exploded") {
		t.Fatalf("response leaks store error: %q", rec.Body.String())
	}
}

func TestSaveSettingsRejectsOversizedBody(t *testing.T) {
	store := &fakeStore{}
	form := "sex=male&birth_date=1990-01-01&height_cm=175&goal_direction=maintain&pad=" + strings.Repeat("x", 5000)
	rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/settings", form)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if store.saveProfileCalls != 0 {
		t.Fatalf("SaveProfile called %d times, want 0", store.saveProfileCalls)
	}
}

func TestSettingsProfileFailure(t *testing.T) {
	store := &fakeStore{profileErr: errors.New("profile query exploded")}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/settings", "")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if strings.Contains(rec.Body.String(), "profile query exploded") {
		t.Fatalf("response leaks store error: %q", rec.Body.String())
	}
}

func TestSaveSnapshotStoresScore(t *testing.T) {
	profile := body.Profile{
		Sex:           body.Male,
		BirthDate:     time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
		HeightCm:      200,
		GoalDirection: "lose",
	}
	history := []body.Snapshot{
		{TakenAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), WeightKg: 82},
		{TakenAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC), WeightKg: 81},
		{TakenAt: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC), WeightKg: 80},
	}
	store := &fakeStore{profile: profile, snapshots: history}
	handler := newTestHandler(t, &fakePinger{}, store)
	bodyJSON := `{"taken_at":"2026-12-22T12:00:00Z","weight_kg":79.5}`

	rec := serve(handler, http.MethodPost, "/snapshots", bodyJSON)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if store.snapshotsCalls != 1 {
		t.Fatalf("Snapshots called %d times, want 1", store.snapshotsCalls)
	}
	if store.lastLimit != scoreHistoryLimit {
		t.Fatalf("Snapshots limit = %d, want %d", store.lastLimit, scoreHistoryLimit)
	}
	if store.saved.Score == nil {
		t.Fatal("saved Score = nil, want computed score")
	}
	want := body.Score(profile, append(history, store.saved), store.saved.TakenAt)
	if *store.saved.Score != want {
		t.Errorf("saved Score = %+v, want %+v", *store.saved.Score, want)
	}
}

func TestSaveSnapshotScoresWithoutEstimate(t *testing.T) {
	store := &fakeStore{profile: body.Profile{
		Sex:           body.Unspecified,
		BirthDate:     time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
		HeightCm:      175,
		GoalDirection: "maintain",
	}}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/snapshots",
		`{"taken_at":"2026-12-22T12:00:00Z","weight_kg":84.3}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if store.saved.Composition != nil || store.saved.FormulaVersion != "" {
		t.Errorf("saved composition/version = %v/%q, want nil/empty", store.saved.Composition, store.saved.FormulaVersion)
	}
	if store.saved.Score == nil {
		t.Fatal("saved Score = nil, want score even without composition")
	}
}

func TestSaveSnapshotWithoutProfileStoresNoScore(t *testing.T) {
	store := &fakeStore{}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/snapshots",
		`{"taken_at":"2026-12-22T12:00:00Z","weight_kg":84.3}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if store.saved.Score != nil {
		t.Errorf("saved Score = %+v, want nil", *store.saved.Score)
	}
	if store.snapshotsCalls != 0 {
		t.Errorf("Snapshots called %d times without profile, want 0", store.snapshotsCalls)
	}
}

func TestSaveSnapshotScoreHistoryError(t *testing.T) {
	store := &fakeStore{
		profile: body.Profile{
			Sex:           body.Male,
			BirthDate:     time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
			HeightCm:      175,
			GoalDirection: "maintain",
		},
		snapshotsErr: errors.New("history exploded"),
	}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/snapshots",
		`{"taken_at":"2026-12-22T12:00:00Z","weight_kg":84.3}`)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if store.calls != 0 {
		t.Fatalf("Save called %d times, want 0", store.calls)
	}
	if strings.Contains(rec.Body.String(), "history exploded") {
		t.Fatalf("response leaks history error: %q", rec.Body.String())
	}
}

func TestDashboardShowsStoredScore(t *testing.T) {
	score := body.ScoreResult{
		Total: 85,
		Parts: body.ScoreParts{Range: 50, Trend: 20, Consistency: 15},
	}
	store := &fakeStore{
		profile: body.Profile{Sex: body.Male, HeightCm: 175},
		snapshots: []body.Snapshot{
			{TakenAt: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), WeightKg: 84.3, Score: &score},
		},
	}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	page := rec.Body.String()
	for _, want := range []string{
		"85",
		"on track",
		"Range: 50",
		"Trend: 20",
		"Consistency: 15",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q", want)
		}
	}
}

func TestDashboardScoreBands(t *testing.T) {
	tests := []struct {
		total int
		want  string
	}{
		{total: 80, want: "on track"},
		{total: 79, want: "steady"},
		{total: 60, want: "steady"},
		{total: 59, want: "drifting"},
		{total: 40, want: "drifting"},
		{total: 39, want: "needs attention"},
	}
	for _, tc := range tests {
		t.Run(tc.want, func(t *testing.T) {
			score := body.ScoreResult{Total: tc.total, Parts: body.ScoreParts{Range: 50, Trend: 20, Consistency: 10}}
			store := &fakeStore{
				profile: body.Profile{Sex: body.Male, HeightCm: 175},
				snapshots: []body.Snapshot{
					{TakenAt: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), WeightKg: 84.3, Score: &score},
				},
			}
			page := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "").Body.String()
			if !strings.Contains(page, tc.want) {
				t.Errorf("page missing band %q", tc.want)
			}
		})
	}
}

func TestDashboardShowsSparseTrend(t *testing.T) {
	score := body.ScoreResult{
		Total: 60,
		Parts: body.ScoreParts{Range: 40, Trend: 15, Consistency: 5, TrendSparse: true},
	}
	store := &fakeStore{
		profile: body.Profile{Sex: body.Male, HeightCm: 175},
		snapshots: []body.Snapshot{
			{TakenAt: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), WeightKg: 84.3, Score: &score},
		},
	}
	page := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "").Body.String()
	for _, want := range []string{"60", "not enough data", "Range: 40", "Trend: 15", "Consistency: 5"} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q", want)
		}
	}
}

func TestDashboardScoreUnavailable(t *testing.T) {
	composition := body.BodyComposition{BMI: 27.5, FatPercent: 28}
	tests := []struct {
		name string
		snap body.Snapshot
	}{
		{
			name: "nil score and nil composition",
			snap: body.Snapshot{TakenAt: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), WeightKg: 84.3},
		},
		{
			name: "nil score with composition",
			snap: body.Snapshot{
				TakenAt:        time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC),
				WeightKg:       84.3,
				Composition:    &composition,
				FormulaVersion: body.FormulaVersion,
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{
				profile:   body.Profile{Sex: body.Male, HeightCm: 175},
				snapshots: []body.Snapshot{tc.snap},
			}
			page := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/", "").Body.String()
			if !strings.Contains(page, "No score stored for this reading.") {
				t.Error("page missing unavailable-score message")
			}
			if !strings.Contains(page, "<td>—</td>") {
				t.Error("history missing em dash for nil score")
			}
		})
	}
}
