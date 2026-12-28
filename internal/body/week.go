package body

import (
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // embed IANA zones for the distroless runtime
)

var (
	// ErrInvalidTimezone marks a timezone name that is not a usable IANA zone.
	ErrInvalidTimezone = errors.New("body: invalid timezone")
	// ErrInvalidWeekStart marks a week_start value that is not a Monday date.
	ErrInvalidWeekStart = errors.New("body: invalid week start")
)

// LoadTimezone validates an IANA timezone name and returns its Location.
// "Local" is rejected because it depends on the host rather than the profile.
func LoadTimezone(name string) (*time.Location, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "Local" {
		return nil, fmt.Errorf("%w: %q", ErrInvalidTimezone, name)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", ErrInvalidTimezone, name)
	}
	return loc, nil
}

// WeekStart returns the Monday date of the Monday–Sunday week containing t in
// loc. The result is a date-only time.Time at midnight UTC, matching a SQL
// date column. Calendar fields are computed in loc and then rebuilt in UTC, so
// midnight and DST transitions never shift the day.
func WeekStart(t time.Time, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	local := t.In(loc)
	year, month, day := local.Date()
	offset := (int(local.Weekday()) + 6) % 7 // Monday = 0, ..., Sunday = 6
	return time.Date(year, month, day-offset, 0, 0, 0, 0, time.UTC)
}

// ValidateWeekStart checks that weekStart represents a Monday calendar date.
// The clock and location are ignored; only the calendar date matters.
func ValidateWeekStart(weekStart time.Time) error {
	if weekStart.IsZero() {
		return fmt.Errorf("%w: date is required", ErrInvalidWeekStart)
	}
	year, month, day := weekStart.Date()
	date := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	if date.Weekday() != time.Monday {
		return fmt.Errorf("%w: %s is a %s, want Monday",
			ErrInvalidWeekStart, date.Format("2006-01-02"), date.Weekday())
	}
	return nil
}
