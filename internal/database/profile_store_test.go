package database

import (
	"context"
	"testing"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
)

func TestStoreSaveProfile(t *testing.T) {
	pool := testPool(t)
	store := New(pool)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := pool.Exec(ctx, "DELETE FROM profile"); err != nil {
		t.Fatalf("clear profile: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM profile"); err != nil {
			t.Errorf("cleanup profile: %v", err)
		}
	})

	goal := 64.5
	tests := []struct {
		name    string
		profile body.Profile
	}{
		{
			name: "male without goal",
			profile: body.Profile{
				Sex:           body.Male,
				BirthDate:     time.Date(1990, time.January, 2, 0, 0, 0, 0, time.UTC),
				HeightCm:      175,
				GoalDirection: "maintain",
			},
		},
		{
			name: "female with goal",
			profile: body.Profile{
				Sex:           body.Female,
				BirthDate:     time.Date(1992, time.February, 2, 0, 0, 0, 0, time.UTC),
				HeightCm:      165,
				GoalDirection: "lose",
				GoalWeightKg:  &goal,
			},
		},
		{
			name: "unspecified sex",
			profile: body.Profile{
				Sex:           body.Unspecified,
				BirthDate:     time.Date(1985, time.June, 15, 0, 0, 0, 0, time.UTC),
				HeightCm:      180,
				GoalDirection: "gain",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := store.SaveProfile(ctx, tc.profile); err != nil {
				t.Fatalf("SaveProfile() error = %v", err)
			}

			got, err := store.Profile(ctx)
			if err != nil {
				t.Fatalf("Profile() error = %v", err)
			}
			if got.Sex != tc.profile.Sex {
				t.Errorf("Sex = %q, want %q", got.Sex, tc.profile.Sex)
			}
			if !got.BirthDate.Equal(tc.profile.BirthDate) {
				t.Errorf("BirthDate = %v, want %v", got.BirthDate, tc.profile.BirthDate)
			}
			if got.HeightCm != tc.profile.HeightCm {
				t.Errorf("HeightCm = %d, want %d", got.HeightCm, tc.profile.HeightCm)
			}
			if got.GoalDirection != tc.profile.GoalDirection {
				t.Errorf("GoalDirection = %q, want %q", got.GoalDirection, tc.profile.GoalDirection)
			}
			if tc.profile.GoalWeightKg == nil {
				if got.GoalWeightKg != nil {
					t.Errorf("GoalWeightKg = %v, want nil", *got.GoalWeightKg)
				}
			} else if got.GoalWeightKg == nil || *got.GoalWeightKg != *tc.profile.GoalWeightKg {
				t.Errorf("GoalWeightKg = %v, want %v", got.GoalWeightKg, *tc.profile.GoalWeightKg)
			}

			var count int
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM profile").Scan(&count); err != nil {
				t.Fatalf("count profile: %v", err)
			}
			if count != 1 {
				t.Fatalf("profile row count = %d, want 1", count)
			}
		})
	}
}

func TestStoreSaveProfileRejectsSchemaViolation(t *testing.T) {
	pool := testPool(t)
	store := New(pool)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	err := store.SaveProfile(ctx, body.Profile{
		Sex:           body.Male,
		BirthDate:     time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC),
		HeightCm:      29,
		GoalDirection: "maintain",
	})
	if err == nil {
		t.Fatal("SaveProfile() error = nil, want height check-constraint error")
	}
}
