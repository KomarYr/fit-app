package database

import (
	"context"
	"strings"
	"testing"
)

func TestOpenRejectsInvalidDSN(t *testing.T) {
	if _, err := Open(context.Background(), "not a postgres url"); err == nil {
		t.Fatalf("Open() error = nil, want error")
	}
}

func TestOpenNeverEchoesPassword(t *testing.T) {
	const secret = "sup3r-s3cret"

	cases := []string{
		"postgres://fit:" + secret + "@",
		"postgres://fit:" + secret + "@localhost:5432/fit?sslmode=bogus",
		"postgres://fit:" + secret + "@localhost:notaport/fit",
	}
	for _, raw := range cases {
		_, err := Open(context.Background(), raw)
		if err == nil {
			t.Fatalf("Open(%q) error = nil, want error", raw)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("Open(%q) error leaks the password: %v", raw, err)
		}
	}
}
