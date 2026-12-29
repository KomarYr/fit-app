package database

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
	"github.com/KomarYr/fit-app/internal/database/sqlc"
	"github.com/jackc/pgx/v5"
)

// Tape reads one Monday week's raw tape row and frozen formula fields. A
// missing row is body.ErrTapeNotFound so the page can render an empty form.
func (s *Store) Tape(ctx context.Context, weekStart time.Time) (body.TapeMeasurement, error) {
	if err := body.ValidateWeekStart(weekStart); err != nil {
		return body.TapeMeasurement{}, fmt.Errorf("read tape: %w", err)
	}
	row, err := s.queries.GetTapeMeasurement(ctx, dateOnly(weekStart))
	if errors.Is(err, pgx.ErrNoRows) {
		return body.TapeMeasurement{}, body.ErrTapeNotFound
	}
	if err != nil {
		return body.TapeMeasurement{}, fmt.Errorf("read tape: %w", err)
	}
	return tapeFromRow(row)
}

// SaveTape creates or replaces the row for a Monday week_start. Raw
// measurements and frozen formula fields are written in one upsert; the
// conflict target is the unique week_start, so corrections never duplicate a
// week. created_at is kept and updated_at is refreshed on replace.
func (s *Store) SaveTape(ctx context.Context, tape body.TapeMeasurement) (body.TapeMeasurement, error) {
	if err := body.ValidateWeekStart(tape.WeekStart); err != nil {
		return body.TapeMeasurement{}, fmt.Errorf("save tape: %w", err)
	}
	if tape.MeasuredOn.IsZero() {
		return body.TapeMeasurement{}, fmt.Errorf("save tape: measured_on is required")
	}
	if err := body.ValidateTapeRaw(tape.NeckCm, tape.WaistCm, tape.HipCm); err != nil {
		return body.TapeMeasurement{}, fmt.Errorf("save tape: %w", err)
	}

	params := sqlc.UpsertTapeMeasurementParams{
		WeekStart:  dateOnly(tape.WeekStart),
		MeasuredOn: dateOnly(tape.MeasuredOn),
		NeckCm:     tape.NeckCm,
		WaistCm:    tape.WaistCm,
		HipCm:      tape.HipCm,
	}
	if tape.Estimate != nil {
		formulaSex, err := tapeFormulaSexCode(tape.Estimate.FormulaSex)
		if err != nil {
			return body.TapeMeasurement{}, fmt.Errorf("save tape: %w", err)
		}
		if tape.Estimate.HeightCmUsed < 30 || tape.Estimate.HeightCmUsed > 250 {
			return body.TapeMeasurement{}, fmt.Errorf("save tape: height_cm_used must be between 30 and 250, got %d", tape.Estimate.HeightCmUsed)
		}
		if tape.Estimate.FormulaSex == body.Female && tape.HipCm == nil {
			return body.TapeMeasurement{}, fmt.Errorf("save tape: hip_cm is required for a female estimate")
		}
		if tape.Estimate.FormulaVersion == "" {
			return body.TapeMeasurement{}, fmt.Errorf("save tape: formula_version is required with an estimate")
		}
		if math.IsNaN(tape.Estimate.BodyFatPct) || math.IsInf(tape.Estimate.BodyFatPct, 0) ||
			tape.Estimate.BodyFatPct < body.MinTapeBodyFatPct || tape.Estimate.BodyFatPct > body.MaxTapeBodyFatPct {
			return body.TapeMeasurement{}, fmt.Errorf("save tape: body_fat_pct must be between %.0f and %.0f, got %v", body.MinTapeBodyFatPct, body.MaxTapeBodyFatPct, tape.Estimate.BodyFatPct)
		}
		height := tape.Estimate.HeightCmUsed
		version := tape.Estimate.FormulaVersion
		pct := tape.Estimate.BodyFatPct
		params.FormulaSex = &formulaSex
		params.HeightCmUsed = &height
		params.FormulaVersion = &version
		params.BodyFatPct = &pct
	}

	row, err := s.queries.UpsertTapeMeasurement(ctx, params)
	if err != nil {
		return body.TapeMeasurement{}, fmt.Errorf("save tape: %w", err)
	}
	return tapeFromRow(row)
}

func tapeFromRow(row sqlc.TapeMeasurement) (body.TapeMeasurement, error) {
	if err := body.ValidateWeekStart(row.WeekStart); err != nil {
		return body.TapeMeasurement{}, fmt.Errorf("decode tape: %w", err)
	}
	row.WeekStart = dateOnly(row.WeekStart)
	row.MeasuredOn = dateOnly(row.MeasuredOn)
	if (row.FormulaSex == nil) != (row.HeightCmUsed == nil) ||
		(row.FormulaSex == nil) != (row.FormulaVersion == nil) ||
		(row.FormulaSex == nil) != (row.BodyFatPct == nil) {
		return body.TapeMeasurement{}, fmt.Errorf("decode tape: formula fields must be set together")
	}

	out := body.TapeMeasurement{
		ID:         row.ID,
		WeekStart:  row.WeekStart,
		MeasuredOn: row.MeasuredOn,
		NeckCm:     row.NeckCm,
		WaistCm:    row.WaistCm,
		HipCm:      row.HipCm,
		CreatedAt:  row.CreatedAt,
		UpdatedAt:  row.UpdatedAt,
	}
	if row.FormulaSex != nil {
		sex, err := tapeSexFromCode(*row.FormulaSex)
		if err != nil {
			return body.TapeMeasurement{}, fmt.Errorf("decode tape: %w", err)
		}
		if *row.FormulaVersion == "" {
			return body.TapeMeasurement{}, fmt.Errorf("decode tape: formula_version is empty")
		}
		if math.IsNaN(*row.BodyFatPct) || math.IsInf(*row.BodyFatPct, 0) ||
			*row.BodyFatPct < body.MinTapeBodyFatPct || *row.BodyFatPct > body.MaxTapeBodyFatPct {
			return body.TapeMeasurement{}, fmt.Errorf("decode tape: body_fat_pct %v outside %.0f-%.0f", *row.BodyFatPct, body.MinTapeBodyFatPct, body.MaxTapeBodyFatPct)
		}
		out.Estimate = &body.TapeEstimate{
			FormulaSex:     sex,
			HeightCmUsed:   *row.HeightCmUsed,
			FormulaVersion: *row.FormulaVersion,
			BodyFatPct:     *row.BodyFatPct,
		}
	}
	return out, nil
}

func tapeFormulaSexCode(sex body.Sex) (string, error) {
	switch sex {
	case body.Male:
		return "m", nil
	case body.Female:
		return "f", nil
	default:
		return "", fmt.Errorf("formula_sex must be %q or %q, got %q", body.Male, body.Female, sex)
	}
}

func tapeSexFromCode(code string) (body.Sex, error) {
	switch code {
	case "m":
		return body.Male, nil
	case "f":
		return body.Female, nil
	default:
		return "", fmt.Errorf("invalid formula_sex %q", code)
	}
}

func dateOnly(t time.Time) time.Time {
	year, month, day := t.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
