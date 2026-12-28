package database

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/KomarYr/fit-app/internal/body"
	"github.com/KomarYr/fit-app/internal/database/sqlc"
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
		Timezone:      row.Timezone,
	}, nil
}

// SaveProfile creates or replaces the singleton profile row. It maps domain
// sex values back to storage codes and passes the optional goal weight through;
// a failed constraint is wrapped, never hidden.
func (s *Store) SaveProfile(ctx context.Context, p body.Profile) error {
	timezone := strings.TrimSpace(p.Timezone)
	if timezone == "" {
		timezone = "UTC"
	}
	if _, err := body.LoadTimezone(timezone); err != nil {
		return fmt.Errorf("save profile: %w", err)
	}
	err := s.queries.UpsertProfile(ctx, sqlc.UpsertProfileParams{
		Sex:           profileSexCode(p.Sex),
		BirthDate:     p.BirthDate,
		HeightCm:      p.HeightCm,
		GoalDirection: p.GoalDirection,
		GoalWeightKg:  p.GoalWeightKg,
		Timezone:      timezone,
	})
	if err != nil {
		return fmt.Errorf("save profile: %w", err)
	}
	return nil
}

// profileSexCode is the write-side inverse of profileSex. An unknown domain
// value maps to x: stored, but the estimate stays unavailable rather than
// guessed.
func profileSexCode(sex body.Sex) string {
	switch sex {
	case body.Male:
		return "m"
	case body.Female:
		return "f"
	default:
		return "x"
	}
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
