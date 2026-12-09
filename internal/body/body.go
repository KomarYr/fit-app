package body

import (
	"context"
	"time"
)

// Snapshot is one measurement, ready to keep.
//
// Impedance, the scale slot, and the composition estimate are optional. A
// manual weight entry has none of them. Weight is carried at the scale's 0.1
// resolution; the store keeps that resolution instead of widening it into
// binary float noise.
type Snapshot struct {
	ID              int64
	TakenAt         time.Time
	WeightKg        float64
	ImpedanceOhm    float64 // 0 when absent
	ImpedanceLowOhm float64 // 0 when absent
	ScaleProfileID  int     // sacale slot 1-8; 0 for a manual entry
	// Composition is the estimate calculated when the snapshot was saved.
	// Keeping it here makes history immutable: changing the profile or the
	// formulas later does not rewrite what the app told the user.
	Composition    *BodyComposition
	FormulaVersion string
	Note           string
}

// Store persists snapshots.
//
// The contract lives next to the domain: the Postgres adapter imports body,
// not the other way round. A handler that needs one method may declare a
// narrower interface of its own; this is the whole module's contract.
type Store interface {
	Save(ctx context.Context, s Snapshot) (Snapshot, error)
}
