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
	ID      int64
	TakenAt time.Time
	// WeekStart is the Monday date of the profile-timezone week containing
	// TakenAt, stored as a date-only UTC time.Time. It is computed at save time
	// so changing the profile timezone later never moves old snapshots.
	WeekStart       time.Time
	WeightKg        float64
	ImpedanceOhm    float64 // 0 when the reading did not include it
	ImpedanceLowOhm float64 // 0 when the reading did not include it
	ScaleProfileID  int     // scale slot 1–8; 0 for a manual entry

	// Composition is the estimate calculated when the snapshot was saved.
	// Keeping it here makes history immutable: changing the profile or the
	// formulas later does not rewrite what the app told the user.
	Composition    *BodyComposition
	FormulaVersion string

	// Score is computed once at save time. Nil when no profile existed;
	// Score and its parts are stored together or not at all.
	Score *ScoreResult

	Note string
}

// Store persists the body module's records: snapshots and the single profile and
// one tape measurement per Monday week.
//
// The contract lives next to the domain: the Postgres adapter imports body,
// not the other way round. A handler that needs one method may declare a
// narrower interface of its own; this is the whole module's contract.
type Store interface {
	Save(ctx context.Context, s Snapshot) (Snapshot, error)
	Snapshots(ctx context.Context, limit int) ([]Snapshot, error)
	Profile(ctx context.Context) (Profile, error)
	SaveProfile(ctx context.Context, p Profile) error
	Tape(ctx context.Context, weekStart time.Time) (TapeMeasurement, error)
	SaveTape(ctx context.Context, tape TapeMeasurement) (TapeMeasurement, error)
}
