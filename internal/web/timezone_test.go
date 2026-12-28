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

func TestSettingsTimezoneFieldDefaultsAndPrefill(t *testing.T) {
	rec := serve(newTestHandler(t, &fakePinger{}, &fakeStore{}), http.MethodGet, "/settings", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	page := rec.Body.String()
	for _, want := range []string{
		`name="timezone"`,
		`value="UTC"`,
		"IANA timezone name",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("empty settings page missing %q", want)
		}
	}

	store := &fakeStore{profile: body.Profile{
		Sex:           body.Male,
		BirthDate:     time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
		HeightCm:      175,
		GoalDirection: "maintain",
		Timezone:      "America/New_York",
	}}
	rec = serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/settings", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if page := rec.Body.String(); !strings.Contains(page, `value="America/New_York"`) {
		t.Error("prefilled settings page missing the saved timezone")
	}
}

func TestSaveSettingsTimezoneRoundTrip(t *testing.T) {
	store := &fakeStore{}
	handler := newTestHandler(t, &fakePinger{}, store)
	form := "sex=female&birth_date=1992-02-02&height_cm=165&timezone=America/New_York&goal_direction=lose&goal_weight_kg=64.5"

	rec := serveForm(handler, http.MethodPost, "/settings", form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if store.saveProfileCalls != 1 {
		t.Fatalf("SaveProfile called %d times, want 1", store.saveProfileCalls)
	}
	if got := store.savedProfile.Timezone; got != "America/New_York" {
		t.Fatalf("saved Timezone = %q, want America/New_York", got)
	}

	rec = serve(handler, http.MethodGet, "/settings", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want %d", rec.Code, http.StatusOK)
	}
	if page := rec.Body.String(); !strings.Contains(page, `value="America/New_York"`) {
		t.Error("settings page did not round-trip the saved timezone")
	}
}

func TestSaveSettingsWithoutTimezoneDefaultsUTC(t *testing.T) {
	store := &fakeStore{}
	rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/settings",
		"sex=male&birth_date=1990-01-01&height_cm=175&goal_direction=maintain")

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if got := store.savedProfile.Timezone; got != "UTC" {
		t.Fatalf("saved Timezone = %q, want UTC default", got)
	}
}

func TestSaveSettingsRejectsInvalidTimezone(t *testing.T) {
	tests := []struct {
		name     string
		timezone string
		kept     string
	}{
		{name: "unknown zone", timezone: "Mars/Olympus", kept: `value="Mars/Olympus"`},
		{name: "empty zone", timezone: "", kept: `value=""`},
		{name: "host local zone", timezone: "Local", kept: `value="Local"`},
		{name: "path traversal", timezone: "../UTC", kept: `value="../UTC"`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			form := "sex=male&birth_date=1990-01-01&height_cm=175&timezone=" + tc.timezone + "&goal_direction=maintain"
			rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/settings", form)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			if store.saveProfileCalls != 0 {
				t.Fatalf("SaveProfile called %d times, want 0", store.saveProfileCalls)
			}
			page := rec.Body.String()
			if !strings.Contains(page, "timezone must be a valid IANA timezone") {
				t.Error("page missing timezone validation error")
			}
			if !strings.Contains(page, tc.kept) {
				t.Errorf("page did not keep entered timezone %q", tc.kept)
			}
		})
	}
}

func TestSaveSnapshotStoresWeekStartInProfileTimezone(t *testing.T) {
	tests := []struct {
		name     string
		timezone string
		takenAt  string
		want     string
	}{
		{
			name:     "new york sunday evening stays in prior week",
			timezone: "America/New_York",
			takenAt:  "2026-12-28T03:30:00Z",
			want:     "2026-12-21",
		},
		{
			name:     "new york monday after midnight starts new week",
			timezone: "America/New_York",
			takenAt:  "2026-12-28T05:30:00Z",
			want:     "2026-12-28",
		},
		{
			name:     "tokyo monday starts new week before utc monday",
			timezone: "Asia/Tokyo",
			takenAt:  "2026-12-27T16:00:00Z",
			want:     "2026-12-28",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{profile: body.Profile{
				Sex:           body.Male,
				BirthDate:     time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
				HeightCm:      175,
				GoalDirection: "maintain",
				Timezone:      tc.timezone,
			}}
			handler := newTestHandler(t, &fakePinger{}, store)
			rec := serve(handler, http.MethodPost, "/snapshots",
				`{"taken_at":"`+tc.takenAt+`","weight_kg":84.3}`)
			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusCreated, rec.Body.String())
			}
			if got := store.saved.WeekStart.Format("2006-01-02"); got != tc.want {
				t.Fatalf("saved WeekStart = %s, want %s", got, tc.want)
			}
			if store.saved.WeekStart.Location() != time.UTC || store.saved.WeekStart.Hour() != 0 {
				t.Errorf("saved WeekStart = %v, want date-only midnight UTC", store.saved.WeekStart)
			}
			if strings.Contains(rec.Body.String(), "week_start") {
				t.Errorf("response JSON gained week_start: %s", rec.Body.String())
			}
			var got snapshotResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if got.WeightKg != 84.3 {
				t.Errorf("response weight = %v, want 84.3", got.WeightKg)
			}
		})
	}
}

func TestSaveSnapshotWithoutProfileUsesUTCWeekStart(t *testing.T) {
	store := &fakeStore{}
	handler := newTestHandler(t, &fakePinger{}, store)
	rec := serve(handler, http.MethodPost, "/snapshots",
		`{"taken_at":"2026-12-28T00:30:00Z","weight_kg":84.3}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if got := store.saved.WeekStart.Format("2006-01-02"); got != "2026-12-28" {
		t.Fatalf("saved WeekStart = %s, want 2026-12-28", got)
	}
	if store.saved.Score != nil {
		t.Errorf("saved Score = %+v, want nil without profile", *store.saved.Score)
	}
}

func TestSaveSnapshotProfileReadFailureStoresNothing(t *testing.T) {
	store := &fakeStore{profileErr: errors.New("profile lookup failed")}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/snapshots",
		`{"taken_at":"2026-12-28T00:30:00Z","weight_kg":84.3}`)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if store.calls != 0 {
		t.Fatalf("Save called %d times, want 0", store.calls)
	}
	if strings.Contains(rec.Body.String(), "profile lookup failed") {
		t.Fatalf("response leaks profile error: %q", rec.Body.String())
	}
}

func TestSaveSnapshotInvalidStoredTimezoneFailsBeforeSave(t *testing.T) {
	store := &fakeStore{profile: body.Profile{
		Sex:           body.Male,
		BirthDate:     time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
		HeightCm:      175,
		GoalDirection: "maintain",
		Timezone:      "Mars/Olympus",
	}}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/snapshots",
		`{"taken_at":"2026-12-28T00:30:00Z","weight_kg":84.3}`)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if store.calls != 0 {
		t.Fatalf("Save called %d times, want 0", store.calls)
	}
}
