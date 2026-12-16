package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config is everything the web binary needs to start.
//
// DatabaseURL carries the Postgres password, so a Config is a secret: never
// log or render it, and Parse errors name the variable without echoing the
// value.
type Config struct {
	Port        int
	AppOrigin   string
	DatabaseURL string
}

const (
	defaultPort      = 3030
	defaultAppOrigin = "http://localhost:3030"
)

// Load reads the process environment and parses it. It is the only impure
// function in the package.
func Load() (Config, error) {
	return Parse(environ())
}

// Parse validates a set of environment variables. It is pure: pass a map,
// get a Config or an error naming the variable that is wrong. DATABASE_URL
// errors name the variable but never include the value.
func Parse(env map[string]string) (Config, error) {
	port, err := parsePort(valueOrDefault(env, "PORT", strconv.Itoa(defaultPort)))
	if err != nil {
		return Config{}, err
	}
	appOrigin, err := parseOrigin(valueOrDefault(env, "APP_ORIGIN", defaultAppOrigin))
	if err != nil {
		return Config{}, err
	}
	databaseURL, err := parseDatabaseURL(env["DATABASE_URL"])
	if err != nil {
		return Config{}, err
	}
	return Config{Port: port, AppOrigin: appOrigin, DatabaseURL: databaseURL}, nil
}

func parsePort(raw string) (int, error) {
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("PORT must be an integer between 1 and 65535, got %q", raw)
	}
	return port, nil
}

func parseOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("APP_ORIGIN must be an absolute URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("APP_ORIGIN must use http or https, got %q", raw)
	}
	if u.Host == "" {
		return "", fmt.Errorf("APP_ORIGIN must include a host, got %q", raw)
	}
	if u.Scheme == "http" && !strings.EqualFold(u.Hostname(), "localhost") {
		return "", fmt.Errorf("APP_ORIGIN must use https unless the host is localhost, got %q", raw)
	}
	if u.Path != "" && u.Path != "/" {
		return "", fmt.Errorf("APP_ORIGIN must not include a path, got %q", raw)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("APP_ORIGIN must not include a query or fragment, got %q", raw)
	}
	return u.Scheme + "://" + u.Host, nil
}

// parseDatabaseURL validates the shape of a Postgres connection URL. It never
// includes raw in an error: raw may contain the database password, and these
// errors are written to the log by main.
func parseDatabaseURL(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("DATABASE_URL is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("DATABASE_URL must be a postgres:// or postgresql:// URL with a host")
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return "", errors.New("DATABASE_URL must use postgres:// or postgresql://")
	}
	if u.Host == "" {
		return "", errors.New("DATABASE_URL must include a host")
	}
	return raw, nil
}

func valueOrDefault(env map[string]string, name, fallback string) string {
	if value, ok := env[name]; ok {
		return value
	}
	return fallback
}

func environ() map[string]string {
	env := make(map[string]string)
	for _, entry := range os.Environ() {
		name, value, ok := strings.Cut(entry, "=")
		if ok {
			env[name] = value
		}
	}
	return env
}
