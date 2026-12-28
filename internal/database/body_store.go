package database

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
	"github.com/KomarYr/fit-app/internal/database/sqlc"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the Postgres adapter for body.Store. Hand-written queries use pool;
// sqlc-generated query methods share the same pool through queries.
type Store struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

var _ body.Store = (*Store)(nil)

// New returns a store backed by pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, queries: sqlc.New(pool)}
}

const saveSQL = `
INSERT INTO snapshots (
	taken_at, week_start, weight_kg, impedance_ohm, impedance_low_ohm,
	scale_profile_id, composition, formula_version, note, score, score_parts
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id, taken_at, week_start, weight_kg, impedance_ohm, impedance_low_ohm,
	scale_profile_id, composition, formula_version, note, score, score_parts`

// Save inserts s and returns it as Postgres stored it: the id is set, nullable
// columns come back as zero values, and numeric columns carry their declared
// 0.1 resolution.
func (s *Store) Save(ctx context.Context, snap body.Snapshot) (body.Snapshot, error) {
	weekStart := snap.WeekStart
	if weekStart.IsZero() {
		if snap.TakenAt.IsZero() {
			return body.Snapshot{}, fmt.Errorf("save snapshot: week_start or taken_at is required")
		}
		weekStart = body.WeekStart(snap.TakenAt, time.UTC)
	}
	if err := body.ValidateWeekStart(weekStart); err != nil {
		return body.Snapshot{}, fmt.Errorf("save snapshot: %w", err)
	}
	year, month, day := weekStart.Date()
	weekStart = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)

	composition, err := encodeComposition(snap.Composition)
	if err != nil {
		return body.Snapshot{}, err
	}
	if (snap.Composition == nil) != (snap.FormulaVersion == "") {
		return body.Snapshot{}, fmt.Errorf("save snapshot: composition and formula version must be set together")
	}

	var (
		scoreValue *int
		scoreParts []byte
	)
	if snap.Score != nil {
		if snap.Score.Total < 0 || snap.Score.Total > 100 {
			return body.Snapshot{}, fmt.Errorf("save snapshot: score %d outside 0-100", snap.Score.Total)
		}
		parts := snap.Score.Parts
		if snap.Score.Total != parts.Range+parts.Trend+parts.Consistency {
			return body.Snapshot{}, fmt.Errorf("save snapshot: score total %d does not equal parts sum", snap.Score.Total)
		}
		encoded, err := encodeScoreParts(parts)
		if err != nil {
			return body.Snapshot{}, err
		}
		total := snap.Score.Total
		scoreValue = &total
		scoreParts = encoded
	}

	var (
		out            body.Snapshot
		impedance      *float64
		impedanceLow   *float64
		scaleProfileID *int
		storedCompose  []byte
		formulaVersion *string
		storedScore    *int
		storedParts    []byte
	)
	err = s.pool.QueryRow(ctx, saveSQL,
		snap.TakenAt,
		weekStart,
		snap.WeightKg,
		nullIfZero(snap.ImpedanceOhm),
		nullIfZero(snap.ImpedanceLowOhm),
		nullIfZero(snap.ScaleProfileID),
		composition,
		nullIfEmpty(snap.FormulaVersion),
		snap.Note,
		scoreValue,
		scoreParts,
	).Scan(
		&out.ID,
		&out.TakenAt,
		&out.WeekStart,
		&out.WeightKg,
		&impedance,
		&impedanceLow,
		&scaleProfileID,
		&storedCompose,
		&formulaVersion,
		&out.Note,
		&storedScore,
		&storedParts,
	)
	if err != nil {
		return body.Snapshot{}, fmt.Errorf("save snapshot: %w", err)
	}

	if impedance != nil {
		out.ImpedanceOhm = *impedance
	}
	if impedanceLow != nil {
		out.ImpedanceLowOhm = *impedanceLow
	}
	if scaleProfileID != nil {
		out.ScaleProfileID = *scaleProfileID
	}
	if formulaVersion != nil {
		out.FormulaVersion = *formulaVersion
	}
	if storedCompose != nil {
		c, err := decodeComposition(storedCompose)
		if err != nil {
			return body.Snapshot{}, fmt.Errorf("save snapshot: decode composition: %w", err)
		}
		out.Composition = c
	}
	if (storedScore == nil) != (storedParts == nil) {
		return body.Snapshot{}, fmt.Errorf("save snapshot: score and score parts must be set together")
	}
	if storedScore != nil {
		parts, err := decodeScoreParts(storedParts)
		if err != nil {
			return body.Snapshot{}, fmt.Errorf("save snapshot: %w", err)
		}
		out.Score = &body.ScoreResult{Total: *storedScore, Parts: parts}
	}
	return out, nil
}

func encodeScoreParts(p body.ScoreParts) ([]byte, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("save snapshot: encode score parts: %w", err)
	}
	return raw, nil
}

func decodeScoreParts(raw []byte) (body.ScoreParts, error) {
	var p body.ScoreParts
	if err := json.Unmarshal(raw, &p); err != nil {
		return body.ScoreParts{}, fmt.Errorf("decode score parts: %w", err)
	}
	return p, nil
}

func encodeComposition(c *body.BodyComposition) ([]byte, error) {
	if c == nil {
		return nil, nil
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("save snapshot: encode composition: %w", err)
	}
	return raw, nil
}

func decodeComposition(raw []byte) (*body.BodyComposition, error) {
	if raw == nil {
		return nil, nil
	}
	var c body.BodyComposition
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("decode composition: %w", err)
	}
	return &c, nil
}

// nullIfZero turns the domain's "not present" sentinel into SQL NULL. A
// negative value is passed through so the CHECK constraint rejects it instead
// of the adapter silently discarding bad data.
func nullIfZero[T comparable](v T) any {
	var zero T
	if v == zero {
		return nil
	}
	return v
}

func nullIfEmpty(v string) any {
	if v == "" {
		return nil
	}
	return v
}
