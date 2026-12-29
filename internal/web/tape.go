package web

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
)

const tapeFormLimit = 4096

type tapeForm struct {
	MeasuredOn string
	NeckCm     string
	WaistCm    string
	HipCm      string
}

type checkinWeekData struct {
	Title     string
	WeekStart string
	Form      tapeForm
	Estimate  *body.TapeEstimate
	Error     string
}

func (s *server) checkinWeek(w http.ResponseWriter, r *http.Request) {
	weekStart, ok := parseWeekPath(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	weekName := weekStart.Format("2006-01-02")
	data := checkinWeekData{
		Title:     "Check in",
		WeekStart: weekName,
	}

	tape, err := s.store.Tape(r.Context(), weekStart)
	switch {
	case err == nil:
		data.Form = formFromTape(tape)
		data.Estimate = tape.Estimate
	case errors.Is(err, body.ErrTapeNotFound):
		// Empty form for a week with no saved tape row yet.
	default:
		slog.Error("web: read tape", "err", err)
		http.Error(w, "could not load check-in", http.StatusInternalServerError)
		return
	}

	s.render(w, r, http.StatusOK, "checkin_week", data)
}

func (s *server) saveTape(w http.ResponseWriter, r *http.Request) {
	weekStart, ok := parseWeekPath(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	weekName := weekStart.Format("2006-01-02")

	r.Body = http.MaxBytesReader(w, r.Body, tapeFormLimit)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	tape, form, err := tapeFromForm(r, weekStart)
	if err != nil {
		s.render(w, r, http.StatusBadRequest, "checkin_week", checkinWeekData{
			Title:     "Check in",
			WeekStart: weekName,
			Form:      form,
			Error:     err.Error(),
		})
		return
	}

	profile, err := s.store.Profile(r.Context())
	profileSet := false
	switch {
	case err == nil:
		profileSet = true
	case errors.Is(err, body.ErrProfileNotFound):
		// Raw tape is still stored; the Navy estimate stays unavailable.
	default:
		slog.Error("web: save tape", "err", err)
		http.Error(w, "could not save tape", http.StatusInternalServerError)
		return
	}

	loc := time.UTC
	if profileSet && profile.Timezone != "" {
		loc, err = body.LoadTimezone(profile.Timezone)
		if err != nil {
			slog.Error("web: save tape", "err", err)
			http.Error(w, "could not save tape", http.StatusInternalServerError)
			return
		}
	}
	if weekStart.After(body.WeekStart(time.Now(), loc)) {
		s.render(w, r, http.StatusBadRequest, "checkin_week", checkinWeekData{
			Title:     "Check in",
			WeekStart: weekName,
			Form:      form,
			Error:     "week_start cannot be in the future",
		})
		return
	}

	if profileSet {
		hip := 0.0
		if tape.HipCm != nil {
			hip = *tape.HipCm
		}
		if estimate, err := body.ComputeNavyTape(
			profile.Sex, profile.HeightCm, tape.NeckCm, tape.WaistCm, hip,
		); err == nil {
			tape.Estimate = &estimate
		}
	}

	if _, err := s.store.SaveTape(r.Context(), tape); err != nil {
		slog.Error("web: save tape", "err", err)
		http.Error(w, "could not save tape", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Location", "/checkins/"+weekName)
	w.WriteHeader(http.StatusSeeOther)
}

// parseWeekPath accepts only a real Monday date in the path. Anything else is
// a missing page (404), not a validation form error.
func parseWeekPath(r *http.Request) (time.Time, bool) {
	weekStart, err := time.Parse("2006-01-02", r.PathValue("week"))
	if err != nil {
		return time.Time{}, false
	}
	if err := body.ValidateWeekStart(weekStart); err != nil {
		return time.Time{}, false
	}
	return weekStart, true
}

// tapeFromForm validates the raw form and returns both the domain tape row
// and the strings as entered, so a 400 re-render keeps the user's input.
func tapeFromForm(r *http.Request, weekStart time.Time) (body.TapeMeasurement, tapeForm, error) {
	form := tapeForm{
		MeasuredOn: strings.TrimSpace(r.PostForm.Get("measured_on")),
		NeckCm:     strings.TrimSpace(r.PostForm.Get("neck_cm")),
		WaistCm:    strings.TrimSpace(r.PostForm.Get("waist_cm")),
		HipCm:      strings.TrimSpace(r.PostForm.Get("hip_cm")),
	}
	tape := body.TapeMeasurement{WeekStart: weekStart}

	if form.MeasuredOn == "" {
		return body.TapeMeasurement{}, form, errors.New("measured_on is required")
	}
	measuredOn, err := time.Parse("2006-01-02", form.MeasuredOn)
	if err != nil || measuredOn.IsZero() {
		return body.TapeMeasurement{},
			form,
			errors.New("measured_on must be a date like 2026-12-21")
	}
	tape.MeasuredOn = measuredOn

	neck, err := parseTapeCm(form.NeckCm, "neck_cm")
	if err != nil {
		return body.TapeMeasurement{}, form, err
	}
	tape.NeckCm = neck

	waist, err := parseTapeCm(form.WaistCm, "waist_cm")
	if err != nil {
		return body.TapeMeasurement{}, form, err
	}
	tape.WaistCm = waist

	if form.HipCm != "" {
		hip, err := parseTapeCm(form.HipCm, "hip_cm")
		if err != nil {
			return body.TapeMeasurement{}, form, err
		}
		tape.HipCm = &hip
	}

	return tape, form, nil
}

func parseTapeCm(raw, field string) (float64, error) {
	if raw == "" {
		return 0, fmt.Errorf("%s is required", field)
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) ||
		value < body.MinTapeCircumferenceCm || value > body.MaxTapeCircumferenceCm {
		return 0, fmt.Errorf(
			"%s must be a number from %.1f to %.0f",
			field,
			body.MinTapeCircumferenceCm,
			body.MaxTapeCircumferenceCm)
	}
	return value, nil
}

func formFromTape(tm body.TapeMeasurement) tapeForm {
	form := tapeForm{
		MeasuredOn: tm.MeasuredOn.Format("2006-01-02"),
		NeckCm:     strconv.FormatFloat(tm.NeckCm, 'f', -1, 64),
		WaistCm:    strconv.FormatFloat(tm.WaistCm, 'f', -1, 64),
	}
	if tm.HipCm != nil {
		form.HipCm = strconv.FormatFloat(*tm.HipCm, 'f', -1, 64)
	}
	return form
}
