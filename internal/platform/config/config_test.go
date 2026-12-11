package config

import (
	"strings"
	"testing"
)

const testDatabaseURL = "postgres://fit:fit@localhost:5432/fit?sslmode=disable"

func TestParse(t *testing.T) {
	cases := []struct {
		name    string
		data    map[string]string
		expect  Config
		wantErr string
	}{
		{
			name: "simple right",
			data: map[string]string{
				"PORT":         "8080",
				"APP_ORIGIN":   "http://localhost:8080",
				"DATABASE_URL": testDatabaseURL,
			},
			expect: Config{Port: 8080, AppOrigin: "http://localhost:8080", DatabaseURL: testDatabaseURL},
		},
		{
			name:   "miss port and origin, set to defaults",
			data:   map[string]string{"DATABASE_URL": testDatabaseURL},
			expect: Config{Port: 3030, AppOrigin: "http://localhost:3030", DatabaseURL: testDatabaseURL},
		},
		{
			name:   "miss port, set to default",
			data:   map[string]string{"APP_ORIGIN": "http://localhost:8080", "DATABASE_URL": testDatabaseURL},
			expect: Config{Port: 3030, AppOrigin: "http://localhost:8080", DatabaseURL: testDatabaseURL},
		},
		{
			name:   "trailing slash is normalized",
			data:   map[string]string{"APP_ORIGIN": "https://fit.example.com/", "DATABASE_URL": testDatabaseURL},
			expect: Config{Port: 3030, AppOrigin: "https://fit.example.com", DatabaseURL: testDatabaseURL},
		},
		{
			name:    "empty port is an error",
			data:    map[string]string{"PORT": ""},
			wantErr: "PORT must be an integer",
		},
		{
			name:    "port is not a number",
			data:    map[string]string{"PORT": "eighty"},
			wantErr: "PORT must be an integer",
		},
		{
			name:    "port is zero",
			data:    map[string]string{"PORT": "0"},
			wantErr: "PORT must be an integer between 1 and 65535",
		},
		{
			name:    "port is negative",
			data:    map[string]string{"PORT": "-30"},
			wantErr: "PORT must be an integer between 1 and 65535",
		},
		{
			name:    "port is too large",
			data:    map[string]string{"PORT": "66999", "APP_ORIGIN": "http://localhost:8080"},
			wantErr: "PORT must be an integer between 1 and 65535",
		},
		{
			name:    "empty origin is an error",
			data:    map[string]string{"APP_ORIGIN": ""},
			wantErr: "APP_ORIGIN must use http or https",
		},
		{
			name:    "origin is relative",
			data:    map[string]string{"APP_ORIGIN": "/fit"},
			wantErr: "APP_ORIGIN must use http or https",
		},
		{
			name:    "origin has no scheme",
			data:    map[string]string{"APP_ORIGIN": "fit.example.com"},
			wantErr: "APP_ORIGIN must use http or https",
		},
		{
			name:    "origin has wrong scheme",
			data:    map[string]string{"PORT": "3030", "APP_ORIGIN": "htt://localhost:8080"},
			wantErr: "APP_ORIGIN must use http or https",
		},
		{
			name:    "origin has no host",
			data:    map[string]string{"APP_ORIGIN": "https://"},
			wantErr: "APP_ORIGIN must include a host",
		},
		{
			name:    "plain http is refused for a real host",
			data:    map[string]string{"APP_ORIGIN": "http://fit.example.com"},
			wantErr: "APP_ORIGIN must use https unless the host is localhost",
		},
		{
			name:   "plain http is allowed for localhost",
			data:   map[string]string{"APP_ORIGIN": "http://LOCALHOST:8080", "DATABASE_URL": testDatabaseURL},
			expect: Config{Port: 3030, AppOrigin: "http://LOCALHOST:8080", DatabaseURL: testDatabaseURL},
		},
		{
			name:    "origin has a path",
			data:    map[string]string{"APP_ORIGIN": "https://fit.example.com/app"},
			wantErr: "APP_ORIGIN must not include a path",
		},
		{
			name:    "origin has a query",
			data:    map[string]string{"APP_ORIGIN": "https://fit.example.com?x=1"},
			wantErr: "APP_ORIGIN must not include a query",
		},
		{
			name:    "origin has a fragment",
			data:    map[string]string{"APP_ORIGIN": "https://fit.example.com#top"},
			wantErr: "APP_ORIGIN must not include a query or fragment",
		},
		{
			name:    "database url is missing",
			data:    map[string]string{"APP_ORIGIN": "http://localhost:3030"},
			wantErr: "DATABASE_URL is required",
		},
		{
			name:    "database url is empty",
			data:    map[string]string{"APP_ORIGIN": "http://localhost:3030", "DATABASE_URL": ""},
			wantErr: "DATABASE_URL is required",
		},
		{
			name:    "database url has the wrong scheme",
			data:    map[string]string{"DATABASE_URL": "mysql://fit:fit@localhost:3306/fit"},
			wantErr: "DATABASE_URL must use postgres:// or postgresql://",
		},
		{
			name:    "database url has no host",
			data:    map[string]string{"DATABASE_URL": "postgres://"},
			wantErr: "DATABASE_URL must include a host",
		},
		{
			name:    "database url has no scheme",
			data:    map[string]string{"DATABASE_URL": "localhost:5432/fit"},
			wantErr: "DATABASE_URL must use postgres:// or postgresql://",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config, err := Parse(tc.data)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Parse() error = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if config != tc.expect {
				t.Fatalf("must be: %+v, got: %+v", tc.expect, config)
			}
		})
	}
}

// TestParseNeverEchoesDatabaseSecret guards the rule that config errors are
// safe to log. A DSN carries a password, so the error may name the variable
// but must never quote the value.
func TestParseNeverEchoesDatabaseSecret(t *testing.T) {
	const secret = "sup3r-s3cret"

	cases := []string{
		"mysql://fit:" + secret + "@localhost:5432/fit",
		"postgres://fit:" + secret + "@",
		"postgres://fit:" + secret + "@localhost:5432/%zz",
	}

	for _, raw := range cases {
		_, err := Parse(map[string]string{"DATABASE_URL": raw})
		if err == nil {
			t.Fatalf("Parse(%q) error = nil, want error", raw)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("Parse(%q) error leaks the password: %v", raw, err)
		}
	}
}

func TestLoad(t *testing.T) {
	t.Setenv("PORT", "9090")
	t.Setenv("APP_ORIGIN", "https://fit.example.com")
	t.Setenv("DATABASE_URL", testDatabaseURL)

	conf, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	must := Config{Port: 9090, AppOrigin: "https://fit.example.com", DatabaseURL: testDatabaseURL}
	if conf != must {
		t.Fatalf("Load() = %+v, want %+v", conf, must)
	}

	t.Run("invalid environment", func(t *testing.T) {
		t.Setenv("PORT", "-30")
		if _, err := Load(); err == nil {
			t.Fatal("Load() error = nil, want error")
		}
	})
}
