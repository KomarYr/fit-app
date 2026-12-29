package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
)

const testWeek = "2026-12-21"

func tapeWeek(t *testing.T) time.Time {
	t.Helper()
	week, err := time.Parse("2006-01-02", testWeek)
	if err != nil {
		t.Fatalf("parse test week: %v", err)
	}
	return week
}

func TestCheckinWeekEmptyForm(t *testing.T) {
	store := &fakeStore{}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/checkins/"+testWeek, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusOK, rec.Body.String())
	}
	if store.tapeCalls != 1 {
		t.Fatalf("Tape called %d times, want 1", store.tapeCalls)
	}
	page := rec.Body.String()
	for _, want := range []string{
		"<title>Check in - Body Composition</title>",
		"Week of 2026-12-21",
		`action="/checkins/2026-12-21/tape"`,
		`name="measured_on"`,
		`name="neck_cm"`,
		`name="waist_cm"`,
		`name="hip_cm"`,
		`value=""`,
		"Navy estimate unavailable",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("empty week page missing %q", want)
		}
	}
}

func TestCheckinWeekPrefilledWithStoredTape(t *testing.T) {
	hip := 105.5
	store := &fakeStore{tapes: map[string]body.TapeMeasurement{
		testWeek: {
			ID:         4,
			WeekStart:  tapeWeek(t),
			MeasuredOn: time.Date(2026, time.December, 23, 0, 0, 0, 0, time.UTC),
			NeckCm:     38,
			WaistCm:    90.5,
			HipCm:      &hip,
			Estimate: &body.TapeEstimate{
				FormulaSex:     body.Female,
				HeightCmUsed:   165,
				FormulaVersion: body.TapeFormulaVersion,
				BodyFatPct:     17.4,
			},
		},
	}}
	rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/checkins/"+testWeek, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	page := rec.Body.String()
	for _, want := range []string{
		`value="2026-12-23"`,
		`value="38"`,
		`value="90.5"`,
		`value="105.5"`,
		"17.4%",
		"navy-v1",
		"165 cm",
		"female",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("prefilled week page missing %q", want)
		}
	}
	if strings.Contains(page, "Navy estimate unavailable") {
		t.Error("prefilled week page with estimate shows unavailable message")
	}
}

func TestCheckinWeekShowsFrozenEstimateAndUnavailable(t *testing.T) {
	tests := []struct {
		name     string
		estimate *body.TapeEstimate
		want     []string
		notWant  []string
	}{
		{
			name: "frozen available estimate",
			estimate: &body.TapeEstimate{
				FormulaSex:     body.Male,
				HeightCmUsed:   175,
				FormulaVersion: body.TapeFormulaVersion,
				BodyFatPct:     14.2,
			},
			want:    []string{"14.2%", "navy-v1", "175 cm", "male"},
			notWant: []string{"Navy estimate unavailable"},
		},
		{
			name:     "unavailable estimate",
			estimate: nil,
			want:     []string{"Navy estimate unavailable"},
			notWant:  []string{"14.2%"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{tapes: map[string]body.TapeMeasurement{
				testWeek: {
					ID:         1,
					WeekStart:  tapeWeek(t),
					MeasuredOn: time.Date(2026, time.December, 22, 0, 0, 0, 0, time.UTC),
					NeckCm:     38,
					WaistCm:    90,
					Estimate:   tc.estimate,
				},
			}}
			page := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/checkins/"+testWeek, "").Body.String()
			for _, want := range tc.want {
				if !strings.Contains(page, want) {
					t.Errorf("page missing %q", want)
				}
			}
			for _, notWant := range tc.notWant {
				if strings.Contains(page, notWant) {
					t.Errorf("page unexpectedly contains %q", notWant)
				}
			}
		})
	}
}

func TestCheckinWeekKeepsFrozenEstimateAfterProfileChange(t *testing.T) {
	store := &fakeStore{profile: body.Profile{Sex: body.Male, HeightCm: 175}}
	handler := newTestHandler(t, &fakePinger{}, store)
	form := url.Values{
		"measured_on": {"2026-12-23"},
		"neck_cm":     {"38"},
		"waist_cm":    {"90"},
	}
	rec := serveForm(handler, http.MethodPost, "/checkins/"+testWeek+"/tape", form.Encode())
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusSeeOther, rec.Body.String())
	}

	// A later profile edit must not rewrite the frozen sex, height, or value.
	store.profile = body.Profile{Sex: body.Female, HeightCm: 160}
	page := serve(handler, http.MethodGet, "/checkins/"+testWeek, "").Body.String()
	for _, want := range []string{
		"14.2%",
		"height used 175 cm",
		"sex used male",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("week page after profile change missing %q", want)
		}
	}
	if strings.Contains(page, "height used 160 cm") {
		t.Error("week page recomputed frozen estimate from the edited profile")
	}
}

func TestSaveTapeCalculatesAndStoresEstimate(t *testing.T) {
	tests := []struct {
		name        string
		profile     body.Profile
		form        url.Values
		wantSex     body.Sex
		wantNeck    float64
		wantWaist   float64
		wantHip     *float64
		wantFat     float64
		wantFormula body.Sex
	}{
		{
			name: "male",
			profile: body.Profile{
				Sex:      body.Male,
				HeightCm: 175,
			},
			form: url.Values{
				"measured_on": {"2026-12-23"},
				"neck_cm":     {"38"},
				"waist_cm":    {"90"},
			},
			wantSex:     body.Male,
			wantNeck:    38,
			wantWaist:   90,
			wantFat:     14.2,
			wantFormula: body.Male,
		},
		{
			name: "female",
			profile: body.Profile{
				Sex:      body.Female,
				HeightCm: 165,
			},
			form: url.Values{
				"measured_on": {"2026-12-24"},
				"neck_cm":     {"33"},
				"waist_cm":    {"85"},
				"hip_cm":      {"105"},
			},
			wantSex:     body.Female,
			wantNeck:    33,
			wantWaist:   85,
			wantHip:     floatPtr(105),
			wantFat:     12.9,
			wantFormula: body.Female,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{profile: tc.profile}
			rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost,
				"/checkins/"+testWeek+"/tape", tc.form.Encode())

			if rec.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusSeeOther, rec.Body.String())
			}
			if got := rec.Header().Get("Location"); got != "/checkins/"+testWeek {
				t.Fatalf("Location = %q, want /checkins/%s", got, testWeek)
			}
			if store.saveTapeCalls != 1 {
				t.Fatalf("SaveTape called %d times, want 1", store.saveTapeCalls)
			}
			saved := store.savedTape
			if got := saved.WeekStart.Format("2006-01-02"); got != testWeek {
				t.Errorf("saved WeekStart = %s, want %s", got, testWeek)
			}
			if got := saved.MeasuredOn.Format("2006-01-02"); got != tc.form.Get("measured_on") {
				t.Errorf("saved MeasuredOn = %s, want %s", got, tc.form.Get("measured_on"))
			}
			if saved.NeckCm != tc.wantNeck || saved.WaistCm != tc.wantWaist {
				t.Errorf("saved neck/waist = %v/%v, want %v/%v", saved.NeckCm, saved.WaistCm, tc.wantNeck, tc.wantWaist)
			}
			if (saved.HipCm == nil) != (tc.wantHip == nil) {
				t.Fatalf("saved HipCm = %v, want %v", saved.HipCm, tc.wantHip)
			}
			if saved.HipCm != nil && *saved.HipCm != *tc.wantHip {
				t.Errorf("saved HipCm = %v, want %v", *saved.HipCm, *tc.wantHip)
			}
			if saved.Estimate == nil {
				t.Fatal("saved Estimate = nil, want calculated estimate")
			}
			if saved.Estimate.BodyFatPct != tc.wantFat {
				t.Errorf("saved BodyFatPct = %v, want %v", saved.Estimate.BodyFatPct, tc.wantFat)
			}
			if saved.Estimate.FormulaSex != tc.wantFormula {
				t.Errorf("saved FormulaSex = %q, want %q", saved.Estimate.FormulaSex, tc.wantFormula)
			}
			if saved.Estimate.HeightCmUsed != tc.profile.HeightCm {
				t.Errorf("saved HeightCmUsed = %d, want %d", saved.Estimate.HeightCmUsed, tc.profile.HeightCm)
			}
			if saved.Estimate.FormulaVersion != body.TapeFormulaVersion {
				t.Errorf("saved FormulaVersion = %q, want %q", saved.Estimate.FormulaVersion, body.TapeFormulaVersion)
			}
		})
	}
}

func TestSaveTapeUpsertsCorrectionForSameWeek(t *testing.T) {
	store := &fakeStore{profile: body.Profile{Sex: body.Male, HeightCm: 175}}
	handler := newTestHandler(t, &fakePinger{}, store)

	first := url.Values{
		"measured_on": {"2026-12-21"},
		"neck_cm":     {"38"},
		"waist_cm":    {"90"},
	}
	rec := serveForm(handler, http.MethodPost, "/checkins/"+testWeek+"/tape", first.Encode())
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("first POST status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	second := url.Values{
		"measured_on": {"2026-12-27"},
		"neck_cm":     {"38.5"},
		"waist_cm":    {"88"},
	}
	rec = serveForm(handler, http.MethodPost, "/checkins/"+testWeek+"/tape", second.Encode())
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("second POST status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if store.saveTapeCalls != 2 {
		t.Fatalf("SaveTape called %d times, want 2", store.saveTapeCalls)
	}
	if len(store.tapes) != 1 {
		t.Fatalf("stored tape rows = %d, want 1 for the week", len(store.tapes))
	}
	saved := store.savedTape
	if saved.WaistCm != 88 || saved.NeckCm != 38.5 || saved.MeasuredOn.Format("2006-01-02") != "2026-12-27" {
		t.Errorf("saved tape = %+v, want corrected values", saved)
	}

	page := serve(handler, http.MethodGet, "/checkins/"+testWeek, "").Body.String()
	for _, want := range []string{`value="38.5"`, `value="88"`, `value="2026-12-27"`} {
		if !strings.Contains(page, want) {
			t.Errorf("week page after correction missing %q", want)
		}
	}
}

func TestSaveTapeUnavailableStatesStoreRawTape(t *testing.T) {
	hip := 105.0
	tests := []struct {
		name    string
		profile *body.Profile
		form    url.Values
	}{
		{
			name: "no profile",
			form: url.Values{
				"measured_on": {"2026-12-23"},
				"neck_cm":     {"38"},
				"waist_cm":    {"90"},
			},
		},
		{
			name:    "profile sex x",
			profile: &body.Profile{Sex: body.Unspecified, HeightCm: 175},
			form: url.Values{
				"measured_on": {"2026-12-23"},
				"neck_cm":     {"38"},
				"waist_cm":    {"90"},
			},
		},
		{
			name:    "invalid profile height",
			profile: &body.Profile{Sex: body.Male, HeightCm: 0},
			form: url.Values{
				"measured_on": {"2026-12-23"},
				"neck_cm":     {"38"},
				"waist_cm":    {"90"},
			},
		},
		{
			name:    "female missing hip",
			profile: &body.Profile{Sex: body.Female, HeightCm: 165},
			form: url.Values{
				"measured_on": {"2026-12-23"},
				"neck_cm":     {"33"},
				"waist_cm":    {"85"},
			},
		},
		{
			name:    "male formula log-domain input",
			profile: &body.Profile{Sex: body.Male, HeightCm: 175},
			form: url.Values{
				"measured_on": {"2026-12-23"},
				"neck_cm":     {"45"},
				"waist_cm":    {"40"},
			},
			// Waist smaller than neck: raw tape is valid, formula unavailable.
		},
		{
			name:    "female with hip still estimates",
			profile: &body.Profile{Sex: body.Female, HeightCm: 165},
			form: url.Values{
				"measured_on": {"2026-12-23"},
				"neck_cm":     {"33"},
				"waist_cm":    {"85"},
				"hip_cm":      {"105"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			if tc.profile != nil {
				store.profile = *tc.profile
			}
			rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost,
				"/checkins/"+testWeek+"/tape", tc.form.Encode())
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusSeeOther, rec.Body.String())
			}
			if store.saveTapeCalls != 1 {
				t.Fatalf("SaveTape called %d times, want 1", store.saveTapeCalls)
			}
			saved := store.savedTape
			if saved.NeckCm != mustFloat(t, tc.form.Get("neck_cm")) ||
				saved.WaistCm != mustFloat(t, tc.form.Get("waist_cm")) {
				t.Errorf("saved raw tape = %+v, want entered values", saved)
			}
			if tc.name == "female with hip still estimates" {
				if saved.Estimate == nil {
					t.Fatal("saved Estimate = nil, want estimate for valid female tape")
				}
				return
			}
			if saved.Estimate != nil {
				t.Errorf("saved Estimate = %+v, want nil unavailable state", *saved.Estimate)
			}
			if hip := saved.HipCm; tc.form.Get("hip_cm") == "" && hip != nil {
				t.Errorf("saved HipCm = %v, want nil", *hip)
			}
		})
	}

	// Extra guard that a valid female row actually keeps its hip value.
	store := &fakeStore{profile: body.Profile{Sex: body.Female, HeightCm: 165}}
	form := url.Values{
		"measured_on": {"2026-12-23"},
		"neck_cm":     {"33"},
		"waist_cm":    {"85"},
		"hip_cm":      {"105"},
	}
	serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost, "/checkins/"+testWeek+"/tape", form.Encode())
	if store.savedTape.HipCm == nil || *store.savedTape.HipCm != hip {
		t.Errorf("saved HipCm = %v, want %v", store.savedTape.HipCm, hip)
	}
}

func TestSaveTapeRejectsFutureWeek(t *testing.T) {
	future := body.WeekStart(time.Now(), time.UTC).AddDate(0, 0, 14).Format("2006-01-02")
	store := &fakeStore{}
	form := url.Values{
		"measured_on": {future},
		"neck_cm":     {"38"},
		"waist_cm":    {"90"},
	}
	rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost,
		"/checkins/"+future+"/tape", form.Encode())

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	if store.saveTapeCalls != 0 {
		t.Fatalf("SaveTape called %d times, want 0", store.saveTapeCalls)
	}
	page := rec.Body.String()
	if !strings.Contains(page, "week_start cannot be in the future") {
		t.Error("future week error missing")
	}
	for _, kept := range []string{`value="38"`, `value="90"`} {
		if !strings.Contains(page, kept) {
			t.Errorf("future week page did not preserve %q", kept)
		}
	}
}

func TestBackdatedWeekIsAllowed(t *testing.T) {
	store := &fakeStore{profile: body.Profile{Sex: body.Male, HeightCm: 175}}
	form := url.Values{
		"measured_on": {"2025-01-02"},
		"neck_cm":     {"38"},
		"waist_cm":    {"90"},
	}
	rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost,
		"/checkins/2025-01-06/tape", form.Encode())
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if store.saveTapeCalls != 1 {
		t.Fatalf("SaveTape called %d times, want 1", store.saveTapeCalls)
	}
	if got := store.savedTape.WeekStart.Format("2006-01-02"); got != "2025-01-06" {
		t.Errorf("saved WeekStart = %s, want 2025-01-06", got)
	}
}

func TestCheckinWeekPathValidation(t *testing.T) {
	paths := []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/checkins/not-a-date"},
		{method: http.MethodGet, path: "/checkins/2026-12-22"},
		{method: http.MethodGet, path: "/checkins/2026-13-40"},
		{method: http.MethodPost, path: "/checkins/2026-12-22/tape"},
		{method: http.MethodPost, path: "/checkins/not-a-date/tape"},
	}
	for _, tc := range paths {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			store := &fakeStore{}
			rec := serve(newTestHandler(t, &fakePinger{}, store), tc.method, tc.path, "")
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusNotFound, rec.Body.String())
			}
			if store.tapeCalls != 0 || store.saveTapeCalls != 0 {
				t.Errorf("store touched for invalid week path: tape=%d saveTape=%d", store.tapeCalls, store.saveTapeCalls)
			}
		})
	}
}

func TestSaveTapeValidationErrors(t *testing.T) {
	tests := []struct {
		name     string
		form     url.Values
		wantMsg  string
		wantKept string
	}{
		{
			name:    "missing measured_on",
			form:    url.Values{"neck_cm": {"38"}, "waist_cm": {"90"}},
			wantMsg: "measured_on is required",
		},
		{
			name:     "invalid measured_on",
			form:     url.Values{"measured_on": {"17/12/2026"}, "neck_cm": {"38"}, "waist_cm": {"90"}},
			wantMsg:  "measured_on must be a date",
			wantKept: `value="17/12/2026"`,
		},
		{
			name:     "missing neck",
			form:     url.Values{"measured_on": {"2026-12-23"}, "waist_cm": {"90"}},
			wantMsg:  "neck_cm is required",
			wantKept: `value="90"`,
		},
		{
			name:     "non-numeric neck",
			form:     url.Values{"measured_on": {"2026-12-23"}, "neck_cm": {"wide"}, "waist_cm": {"90"}},
			wantMsg:  "neck_cm must be a number",
			wantKept: `value="wide"`,
		},
		{
			name:     "zero waist",
			form:     url.Values{"measured_on": {"2026-12-23"}, "neck_cm": {"38"}, "waist_cm": {"0"}},
			wantMsg:  "waist_cm must be a number",
			wantKept: `value="0"`,
		},
		{
			name:     "below stored precision",
			form:     url.Values{"measured_on": {"2026-12-23"}, "neck_cm": {"0.04"}, "waist_cm": {"90"}},
			wantMsg:  "neck_cm must be a number",
			wantKept: `value="0.04"`,
		},
		{
			name:     "waist over max",
			form:     url.Values{"measured_on": {"2026-12-23"}, "neck_cm": {"38"}, "waist_cm": {"301"}},
			wantMsg:  "waist_cm must be a number",
			wantKept: `value="301"`,
		},
		{
			name:     "negative hip",
			form:     url.Values{"measured_on": {"2026-12-23"}, "neck_cm": {"38"}, "waist_cm": {"90"}, "hip_cm": {"-5"}},
			wantMsg:  "hip_cm must be a number",
			wantKept: `value="-5"`,
		},
		{
			name:     "NaN hip",
			form:     url.Values{"measured_on": {"2026-12-23"}, "neck_cm": {"38"}, "waist_cm": {"90"}, "hip_cm": {"NaN"}},
			wantMsg:  "hip_cm must be a number",
			wantKept: `value="NaN"`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{profile: body.Profile{Sex: body.Male, HeightCm: 175}}
			rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost,
				"/checkins/"+testWeek+"/tape", tc.form.Encode())
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body %q", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			if store.saveTapeCalls != 0 {
				t.Fatalf("SaveTape called %d times, want 0", store.saveTapeCalls)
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

func TestSaveTapeStoreFailures(t *testing.T) {
	t.Run("tape read failure on GET", func(t *testing.T) {
		store := &fakeStore{tapeErr: errors.New("tape query exploded")}
		rec := serve(newTestHandler(t, &fakePinger{}, store), http.MethodGet, "/checkins/"+testWeek, "")
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if strings.Contains(rec.Body.String(), "tape query exploded") {
			t.Fatalf("response leaks store error: %q", rec.Body.String())
		}
	})

	t.Run("profile read failure on POST", func(t *testing.T) {
		store := &fakeStore{profileErr: errors.New("profile query exploded")}
		form := url.Values{"measured_on": {"2026-12-23"}, "neck_cm": {"38"}, "waist_cm": {"90"}}
		rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost,
			"/checkins/"+testWeek+"/tape", form.Encode())
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if store.saveTapeCalls != 0 {
			t.Fatalf("SaveTape called %d times, want 0", store.saveTapeCalls)
		}
		if strings.Contains(rec.Body.String(), "profile query exploded") {
			t.Fatalf("response leaks profile error: %q", rec.Body.String())
		}
	})

	t.Run("save failure on POST", func(t *testing.T) {
		store := &fakeStore{
			profile:     body.Profile{Sex: body.Male, HeightCm: 175},
			saveTapeErr: errors.New("insert exploded"),
		}
		form := url.Values{"measured_on": {"2026-12-23"}, "neck_cm": {"38"}, "waist_cm": {"90"}}
		rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost,
			"/checkins/"+testWeek+"/tape", form.Encode())
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if strings.Contains(rec.Body.String(), "insert exploded") {
			t.Fatalf("response leaks store error: %q", rec.Body.String())
		}
	})

	t.Run("invalid stored timezone fails before save", func(t *testing.T) {
		store := &fakeStore{profile: body.Profile{
			Sex:      body.Male,
			HeightCm: 175,
			Timezone: "Mars/Olympus",
		}}
		form := url.Values{"measured_on": {"2026-12-23"}, "neck_cm": {"38"}, "waist_cm": {"90"}}
		rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost,
			"/checkins/"+testWeek+"/tape", form.Encode())
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if store.saveTapeCalls != 0 {
			t.Fatalf("SaveTape called %d times, want 0", store.saveTapeCalls)
		}
	})
}

func TestSaveTapeRejectsOversizedForm(t *testing.T) {
	store := &fakeStore{profile: body.Profile{Sex: body.Male, HeightCm: 175}}
	form := url.Values{
		"measured_on": {"2026-12-23"},
		"neck_cm":     {"38"},
		"waist_cm":    {"90"},
		"pad":         {strings.Repeat("x", 5000)},
	}
	rec := serveForm(newTestHandler(t, &fakePinger{}, store), http.MethodPost,
		"/checkins/"+testWeek+"/tape", form.Encode())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if store.saveTapeCalls != 0 {
		t.Fatalf("SaveTape called %d times, want 0", store.saveTapeCalls)
	}
}

func floatPtr(v float64) *float64 {
	return &v
}

func mustFloat(t *testing.T, raw string) float64 {
	t.Helper()
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return value
}
