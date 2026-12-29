package web

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
)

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
