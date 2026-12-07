package config

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		name    string
		data    map[string]string
		expect  Config
		wantErr string
	}{
		{
			name:   "simple right",
			data:   map[string]string{"PORT": "8080", "APP_ORIGIN": "http://localhost:8080"},
			expect: Config{Port: 8080, AppOrigin: "http://localhost:8080"},
		},
		{
			name:   "miss both, set to defaults",
			data:   map[string]string{},
			expect: Config{Port: 3030, AppOrigin: "http://localhost:3030"},
		},
		{
			name:   "miss port, set to default",
			data:   map[string]string{"APP_ORIGIN": "http://localhost:8080"},
			expect: Config{Port: 3030, AppOrigin: "http://localhost:8080"},
		},
		{
			name:   "trailing slash is normalized",
			data:   map[string]string{"APP_ORIGIN": "https://fit.example.com/"},
			expect: Config{Port: 3030, AppOrigin: "https://fit.example.com"},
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

func TestLoad(t *testing.T) {
	t.Setenv("PORT", "9090")
	t.Setenv("APP_ORIGIN", "https://fit.example.com")

	conf, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	must := Config{Port: 9090, AppOrigin: "https://fit.example.com"}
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
