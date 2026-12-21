package database

import (
	"context"
	"fmt"

	"github.com/KomarYr/fit-app/internal/body"
)

// Snapshots reads up to limit snapshots newest-first, decoding the composition
// JSONB stored with each row. A manual or unavailable entry comes back with
// nil Composition and empty FormulaVersion, exactly as it was saved.
func (s *Store) Snapshots(ctx context.Context, limit int) ([]body.Snapshot, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("list snapshots: limit must be positive, got %d", limit)
	}
	rows, err := s.queries.ListSnapshots(ctx, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("list snapshots: %w", err)
	}

	out := make([]body.Snapshot, 0, len(rows))
	for _, row := range rows {
		composition, err := decodeComposition(row.Composition)
		if err != nil {
			return nil, fmt.Errorf("list snapshots: id %d: %w", row.ID, err)
		}
		out = append(out, body.Snapshot{
			ID:              row.ID,
			TakenAt:         row.TakenAt,
			WeightKg:        row.WeightKg,
			ImpedanceOhm:    valueOrZero(row.ImpedanceOhm),
			ImpedanceLowOhm: valueOrZero(row.ImpedanceLowOhm),
			ScaleProfileID:  valueOrZero(row.ScaleProfileID),
			Composition:     composition,
			FormulaVersion:  valueOrZero(row.FormulaVersion),
			Note:            row.Note,
		})
	}
	return out, nil
}

// valueOrZero turns a nullable generated column into the domain's zero value
// for "not present".
func valueOrZero[T any](p *T) T {
	var zero T
	if p != nil {
		return *p
	}
	return zero
}
