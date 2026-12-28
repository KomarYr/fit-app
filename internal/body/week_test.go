package body

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestLoadTimezone(t *testing.T) {
	for _, name := range []string{"UTC", "America/New_York", "Europe/Lisbon", "Asia/Tokyo"} {
		t.Run(name, func(t *testing.T) {
			loc, err := LoadTimezone(name)
			if err != nil {
				t.Fatalf("LoadTimezone(%q) error = %v", name, err)
			}
			if loc == nil {
				t.Fatalf("LoadTimezone(%q) = nil", name)
			}
		})
	}

	for _, name := range []string{"", "   ", "Local", "Mars/Olympus", "../etc/passwd"} {
		t.Run("invalid "+name, func(t *testing.T) {
			_, err := LoadTimezone(name)
			if !errors.Is(err, ErrInvalidTimezone) {
				t.Fatalf("LoadTimezone(%q) error = %v, want ErrInvalidTimezone", name, err)
			}
			if name != "" && !strings.Contains(err.Error(), name) && name != "   " {
				t.Errorf("LoadTimezone(%q) error %q does not name the input", name, err)
			}
		})
	}
}

func TestWeekStart(t *testing.T) {
	ny, err := LoadTimezone("America/New_York")
	if err != nil {
		t.Fatalf("LoadTimezone error = %v", err)
	}
	tokyo, err := LoadTimezone("Asia/Tokyo")
	if err != nil {
		t.Fatalf("LoadTimezone error = %v", err)
	}

	tests := []struct {
		name string
		at   time.Time
		loc  *time.Location
		want string
	}{
		{
			name: "monday midnight local",
			at:   time.Date(2026, 12, 28, 0, 0, 0, 0, ny),
			loc:  ny,
			want: "2026-12-28",
		},
		{
			name: "sunday last second local",
			at:   time.Date(2026, 12, 27, 23, 59, 59, 999999999, ny),
			loc:  ny,
			want: "2026-12-21",
		},
		{
			name: "utc monday just before local monday",
			at:   time.Date(2026, 12, 28, 3, 30, 0, 0, time.UTC),
			loc:  ny,
			want: "2026-12-21",
		},
		{
			name: "utc monday just after local monday",
			at:   time.Date(2026, 12, 28, 5, 30, 0, 0, time.UTC),
			loc:  ny,
			want: "2026-12-28",
		},
		{
			name: "tokyo is already monday",
			at:   time.Date(2026, 12, 27, 20, 0, 0, 0, time.UTC),
			loc:  tokyo,
			want: "2026-12-28",
		},
		{
			name: "backdated across year",
			at:   time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC),
			loc:  time.UTC,
			want: "2025-12-29",
		},
		{
			name: "spring forward before local midnight",
			at:   time.Date(2026, 3, 9, 3, 30, 0, 0, time.UTC),
			loc:  ny,
			want: "2026-03-02",
		},
		{
			name: "spring forward after local midnight",
			at:   time.Date(2026, 3, 9, 4, 30, 0, 0, time.UTC),
			loc:  ny,
			want: "2026-03-09",
		},
		{
			name: "fall back before local midnight",
			at:   time.Date(2026, 11, 2, 4, 30, 0, 0, time.UTC),
			loc:  ny,
			want: "2026-10-26",
		},
		{
			name: "fall back after local midnight",
			at:   time.Date(2026, 11, 2, 5, 30, 0, 0, time.UTC),
			loc:  ny,
			want: "2026-11-02",
		},
		{
			name: "nil location uses utc",
			at:   time.Date(2026, 12, 28, 3, 30, 0, 0, time.UTC),
			loc:  nil,
			want: "2026-12-28",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := WeekStart(tc.at, tc.loc)
			if got.Format("2006-01-02") != tc.want {
				t.Fatalf("WeekStart() = %s, want %s", got.Format("2006-01-02"), tc.want)
			}
			if got.Location() != time.UTC || got.Hour() != 0 || got.Minute() != 0 || got.Second() != 0 || got.Nanosecond() != 0 {
				t.Errorf("WeekStart() = %v, want date-only midnight UTC", got)
			}
			if err := ValidateWeekStart(got); err != nil {
				t.Errorf("ValidateWeekStart(WeekStart()) error = %v", err)
			}
		})
	}
}

func TestWeekStartMapsWholeWeekToSameMonday(t *testing.T) {
	loc, err := LoadTimezone("Europe/Lisbon")
	if err != nil {
		t.Fatalf("LoadTimezone error = %v", err)
	}
	for hour := 0; hour < 24; hour++ {
		for _, day := range []int{21, 22, 23, 24, 25, 26, 27} {
			at := time.Date(2026, 12, day, hour, 0, 0, 0, loc)
			if got := WeekStart(at, loc).Format("2006-01-02"); got != "2026-12-21" {
				t.Fatalf("WeekStart(%s) = %s, want 2026-12-21", at, got)
			}
		}
	}
}

func TestValidateWeekStart(t *testing.T) {
	valid := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	if err := ValidateWeekStart(valid); err != nil {
		t.Fatalf("ValidateWeekStart(Monday) error = %v", err)
	}

	for _, tc := range []struct {
		name string
		date time.Time
	}{
		{name: "zero time", date: time.Time{}},
		{name: "tuesday", date: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)},
		{name: "sunday", date: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateWeekStart(tc.date)
			if !errors.Is(err, ErrInvalidWeekStart) {
				t.Fatalf("ValidateWeekStart(%v) error = %v, want ErrInvalidWeekStart", tc.date, err)
			}
		})
	}
}
