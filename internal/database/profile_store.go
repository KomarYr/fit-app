package database

import (
	"context"
	"errors"
	"fmt"

	"github.com/KomarYr/fit-app/internal/body"
	"github.com/jackc/pgx/v5"
)

// Profile reads the singleton profile row and translates storage codes into
// domain values. A missing row is body.ErrProfileNotFound, not a generic
// failure: saving a reading still works before the profile is set up.
func (s *Store) Profile(ctx context.Context) (body.Profile, error) {
	row, err := s.queries.GetProfile(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return body.Profile{}, body.ErrProfileNotFound
	}
	if err != nil {
		return body.Profile{}, fmt.Errorf("read profile: %w", err)
	}
	return body.Profile{
		Sex:           profileSex(row.Sex),
		BirthDate:     row.BirthDate,
		HeightCm:      row.HeightCm,
		GoalDirection: row.GoalDirection,
		GoalWeightKg:  row.GoalWeightKg,
	}, nil
}

// profileSex turns the schema's compact codes (m, f, x) into domain values.
// An unknown value is treated like x: the estimate is unavailable, not guessed.
func profileSex(code string) body.Sex {
	switch code {
	case "m":
		return body.Male
	case "f":
		return body.Female
	default:
		return body.Unspecified
	}
}
