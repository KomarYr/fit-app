package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
)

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
