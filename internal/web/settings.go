package web

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
)

type settingsForm struct {
	Sex           string
	BirthDate     string
	HeightCm      string
	GoalDirection string
	GoalWeightKg  string
	Timezone      string
}

type settingsData struct {
	Title string
	Form  settingsForm
	Saved bool
	Error string
}

func (s *server) settingsPage(w http.ResponseWriter, r *http.Request) {
	saved := r.URL.Query().Get("saved") == "1"

	profile, err := s.store.Profile(r.Context())
	switch {
	case err == nil:
		s.render(w, r, http.StatusOK, "settings", settingsData{
			Title: "Settings",
			Form:  formFromProfile(profile),
			Saved: saved,
		})
	case errors.Is(err, body.ErrProfileNotFound):
		s.render(w, r, http.StatusOK, "settings", settingsData{
			Title: "Settings",
			Form:  settingsForm{GoalDirection: "maintain", Timezone: "UTC"},
			Saved: saved,
		})
	default:
		slog.Error("web: read profile", "err", err)
		http.Error(w, "could not load settings", http.StatusInternalServerError)
	}
}

func (s *server) saveSettings(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	profile, form, err := profileFromForm(r)
	if err != nil {
		s.render(w, r, http.StatusBadRequest, "settings", settingsData{
			Title: "Settings",
			Form:  form,
			Error: err.Error(),
		})
		return
	}

	if err := s.store.SaveProfile(r.Context(), profile); err != nil {
		slog.Error("web: save profile", "err", err)
		http.Error(w, "could not save profile", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/settings?saved=1", http.StatusSeeOther)
}

// profileFromForm validates the raw form and returns both the domain profile
// and the strings as entered, so a rejected form can be re-rendered without
// losing the user's input. Bounds match the schema constraints and the formula
// domain; the database CHECK remains the backstop.
func profileFromForm(r *http.Request) (body.Profile, settingsForm, error) {
	form := settingsForm{
		Sex:           strings.TrimSpace(r.PostForm.Get("sex")),
		BirthDate:     strings.TrimSpace(r.PostForm.Get("birth_date")),
		HeightCm:      strings.TrimSpace(r.PostForm.Get("height_cm")),
		GoalDirection: strings.TrimSpace(r.PostForm.Get("goal_direction")),
		GoalWeightKg:  strings.TrimSpace(r.PostForm.Get("goal_weight_kg")),
		Timezone:      strings.TrimSpace(r.PostForm.Get("timezone")),
	}
	// Older forms sent no timezone field; keep them on the schema default. An
	// explicitly empty timezone is rejected below.
	if _, ok := r.PostForm["timezone"]; !ok {
		form.Timezone = "UTC"
	}
	profile := body.Profile{
		Sex:           body.Sex(form.Sex),
		GoalDirection: form.GoalDirection,
	}

	if form.Sex != string(body.Male) && form.Sex != string(body.Female) && form.Sex != string(body.Unspecified) {
		return body.Profile{}, form, errors.New("sex must be male, female or x")
	}

	birthDate, err := time.Parse("2006-01-02", form.BirthDate)
	if err != nil {
		return body.Profile{}, form, errors.New("birth_date must be a date like 1990-01-01")
	}
	age := body.AgeAt(birthDate, time.Now().UTC())
	if age < 0 || age > 120 {
		return body.Profile{}, form, errors.New("birth_date must give an age between 0 and 120")
	}
	profile.BirthDate = birthDate

	height, err := strconv.Atoi(form.HeightCm)
	if err != nil || height < 30 || height > 250 {
		return body.Profile{}, form, errors.New("height_cm must be a whole number between 30 and 250")
	}
	profile.HeightCm = height

	if form.GoalDirection != "lose" && form.GoalDirection != "maintain" && form.GoalDirection != "gain" {
		return body.Profile{}, form, errors.New("goal_direction must be lose, maintain or gain")
	}

	if form.GoalWeightKg != "" {
		goal, err := strconv.ParseFloat(form.GoalWeightKg, 64)
		if err != nil || math.IsNaN(goal) || math.IsInf(goal, 0) || goal <= 0 || goal > 500 {
			return body.Profile{}, form, errors.New("goal_weight_kg must be empty or greater than 0 and at most 500")
		}
		profile.GoalWeightKg = &goal
	}

	if _, err := body.LoadTimezone(form.Timezone); err != nil {
		return body.Profile{}, form, errors.New("timezone must be a valid IANA timezone such as UTC or America/New_York")
	}
	profile.Timezone = form.Timezone

	return profile, form, nil
}

func formFromProfile(p body.Profile) settingsForm {
	timezone := p.Timezone
	if timezone == "" {
		timezone = "UTC"
	}
	form := settingsForm{
		Sex:           string(p.Sex),
		BirthDate:     p.BirthDate.Format("2006-01-02"),
		HeightCm:      strconv.Itoa(p.HeightCm),
		GoalDirection: p.GoalDirection,
		Timezone:      timezone,
	}
	if p.GoalWeightKg != nil {
		form.GoalWeightKg = strconv.FormatFloat(*p.GoalWeightKg, 'f', -1, 64)
	}
	return form
}
