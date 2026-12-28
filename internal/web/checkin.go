package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
)

// scoreHistoryLimit bounds how many prior snapshots the save path gives Score.
// 28 days at three readings a day fits inside it; the candidate reading is
// appended to the slice, not fetched back from the store.
const scoreHistoryLimit = 100

func (s *server) checkin(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, "checkin", pageData{Title: "Check in"})
}

type snapshotRequest struct {
	TakenAt         time.Time `json:"taken_at"`
	WeightKg        float64   `json:"weight_kg"`
	ImpedanceOhm    float64   `json:"impedance_ohm"`
	ImpedanceLowOhm float64   `json:"impedance_low_ohm"`
	ScaleProfileID  int       `json:"scale_profile_id"`
}

type snapshotResponse struct {
	ID              int64     `json:"id"`
	TakenAt         time.Time `json:"taken_at"`
	WeightKg        float64   `json:"weight_kg"`
	ImpedanceOhm    float64   `json:"impedance_ohm,omitempty"`
	ImpedanceLowOhm float64   `json:"impedance_low_ohm,omitempty"`
	ScaleProfileID  int       `json:"scale_profile_id,omitempty"`
}

func (s *server) saveSnapshot(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var req snapshotRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	if err := validateSnapshotRequest(req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	snap := body.Snapshot{
		TakenAt:         req.TakenAt,
		WeightKg:        req.WeightKg,
		ImpedanceOhm:    req.ImpedanceOhm,
		ImpedanceLowOhm: req.ImpedanceLowOhm,
		ScaleProfileID:  req.ScaleProfileID,
	}

	// The composition is a labelled estimate computed once, at save time.
	// It stays absent (and formula+version with it) when no profile exists,
	// the profile sex is "x", or a manual entry has no impedance.
	profile, err := s.store.Profile(r.Context())
	switch {
	case err == nil:
		timezone := profile.Timezone
		if timezone == "" {
			timezone = "UTC"
		}
		loc, err := body.LoadTimezone(timezone)
		if err != nil {
			slog.Error("web: save snapshot", "err", err)
			http.Error(w, "could not save snapshot", http.StatusInternalServerError)
			return
		}
		snap.WeekStart = body.WeekStart(snap.TakenAt, loc)
		if composition, ok := body.Estimate(
			snap.WeightKg, snap.ImpedanceOhm, snap.ImpedanceLowOhm,
			profile, snap.TakenAt,
		); ok {
			snap.Composition = &composition
			snap.FormulaVersion = body.FormulaVersion
		}
		recent, err := s.store.Snapshots(r.Context(), scoreHistoryLimit)
		if err != nil {
			slog.Error("web: save snapshot", "err", err)
			http.Error(w, "could not save snapshot", http.StatusInternalServerError)
			return
		}
		recent = append(recent, snap)
		score := body.Score(profile, recent, snap.TakenAt)
		snap.Score = &score
	case errors.Is(err, body.ErrProfileNotFound):
		// Save reading without an estimate until a profile is set up; UTC is
		// the profile timezone fallback for the stored week key.
		snap.WeekStart = body.WeekStart(snap.TakenAt, time.UTC)
	default:
		slog.Error("web: save snapshot", "err", err)
		http.Error(w, "could not save snapshot", http.StatusInternalServerError)
		return
	}

	saved, err := s.store.Save(r.Context(), snap)
	if err != nil {
		slog.Error("web: save snapshot", "err", err)
		http.Error(w, "could not save snapshot", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(snapshotResponse{
		ID:              saved.ID,
		TakenAt:         saved.TakenAt,
		WeightKg:        saved.WeightKg,
		ImpedanceOhm:    saved.ImpedanceOhm,
		ImpedanceLowOhm: saved.ImpedanceLowOhm,
		ScaleProfileID:  saved.ScaleProfileID,
	}); err != nil {
		slog.Error("web: write snapshot response", "err", err)
	}
}

func validateSnapshotRequest(req snapshotRequest) error {
	if req.TakenAt.IsZero() {
		return errors.New("taken_at is required")
	}
	if req.WeightKg <= 0 || req.WeightKg > 500 {
		return fmt.Errorf("weight_kg must be > 0 and <= 500, got %v", req.WeightKg)
	}
	if req.ImpedanceOhm < 0 || req.ImpedanceOhm > 5000 {
		return fmt.Errorf("impedance_ohm must be between 0 and 5000, got %v", req.ImpedanceOhm)
	}
	if req.ImpedanceLowOhm < 0 || req.ImpedanceLowOhm > 5000 {
		return fmt.Errorf("impedance_low_ohm must be between 0 and 5000, got %v", req.ImpedanceLowOhm)
	}
	if req.ScaleProfileID < 0 || req.ScaleProfileID > 8 {
		return fmt.Errorf("scale_profile_id must be 0 (manual) or 1-8, got %d", req.ScaleProfileID)
	}
	return nil
}
