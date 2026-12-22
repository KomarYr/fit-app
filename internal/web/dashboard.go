package web

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/KomarYr/fit-app/internal/body"
)

// recentLimit is how many snapshots the dashboard loads: the first is the
// latest snapshot card, and the list is the BMI/estimate history table.
const recentLimit = 30

type dashboardData struct {
	Title      string
	Latest     *body.Snapshot
	History    []body.Snapshot
	ProfileSet bool
}

func (s *server) dashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	snapshots, err := s.store.Snapshots(ctx, recentLimit)
	if err != nil {
		slog.Error("web: read snapshots", "err", err)
		http.Error(w, "could not load dashboard", http.StatusInternalServerError)
		return
	}

	_, err = s.store.Profile(ctx)
	profileSet := err == nil
	if err != nil && !errors.Is(err, body.ErrProfileNotFound) {
		slog.Error("web: read profile", "err", err)
		http.Error(w, "could not load dashboard", http.StatusInternalServerError)
		return
	}

	data := dashboardData{
		Title:      "Dashboard",
		History:    snapshots,
		ProfileSet: profileSet,
	}
	if len(snapshots) > 0 {
		data.Latest = &snapshots[0]
	}

	s.render(w, r, http.StatusOK, "dashboard", data)
}
