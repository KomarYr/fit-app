// Package web is the HTTP surface: routes, templates and page handlers.
// cmd/web wires its dependencies and passes the embedded asset filesystem.
package web

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/KomarYr/fit-app/internal/body"
)

// readyTimeout bounds a readiness probe. A probe that waits longer than the
// platform's own timeout is a probe that lies.
const readyTimeout = 2 * time.Second

// pinger is the narrowest thing a readiness check needs. *pgxpool.Pool has
// this method; the test fake has this method; neither type is named here.
type pinger interface {
	Ping(ctx context.Context) error
}

type server struct {
	db        pinger
	store     body.Store
	templates *template.Template
}

// New builds the HTTP handler. assets must contain templates/*.html and a
// static/ directory; the embedded package web satisfies it. Templates are
// parsed once here, so a broken template fails before the server listens.
func New(db pinger, store body.Store, assets fs.FS) (http.Handler, error) {
	templates, err := template.New("pages").Funcs(template.FuncMap{
		"documentTitle": documentTitle,
	}).ParseFS(assets, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}

	staticFS, err := fs.Sub(assets, "static")
	if err != nil {
		return nil, fmt.Errorf("static assets: %w", err)
	}

	s := &server{db: db, store: store, templates: templates}
	mux := http.NewServeMux()

	// Liveness: the process is up and serving. It deliberately does not touch
	// the database. A database blip must not restart a healthy process.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "ok")
	})

	// Readiness: this instance can serve requests that need the database.
	// A failure here removes the instance from the load balancer; it does not
	// restart it.
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
		defer cancel()

		if err := db.Ping(ctx); err != nil {
			slog.Warn("web: not ready", "err", err)
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "ok")
	})

	mux.HandleFunc("GET /{$}", s.dashboard)
	mux.HandleFunc("GET /checkin", s.checkin)
	mux.HandleFunc("GET /checkins/{week}", s.checkinWeek)
	mux.HandleFunc("POST /checkins/{week}/tape", s.saveTape)
	mux.HandleFunc("POST /snapshots", s.saveSnapshot)
	mux.HandleFunc("GET /settings", s.settingsPage)
	mux.HandleFunc("POST /settings", s.saveSettings)
	mux.Handle("GET /static/", http.StripPrefix("/static/", staticFiles(staticFS)))

	return mux, nil
}

type pageData struct {
	Title string
}

func (s *server) render(w http.ResponseWriter, r *http.Request, status int, name string, data any) {
	var buf bytes.Buffer
	if err := s.templates.ExecuteTemplate(&buf, name, data); err != nil {
		slog.Error("web: render template", "template", name, "err", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := buf.WriteTo(w); err != nil {
		slog.Error("web: write response", "path", r.URL.Path, "err", err)
	}
}

// staticFiles serves the embedded assets with the wasm MIME type and a
// revalidation header: file names are stable, so a browser must not keep an old
// s400.wasm after a deploy.
func staticFiles(fsys fs.FS) http.Handler {
	files := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		if strings.HasSuffix(r.URL.Path, ".wasm") {
			w.Header().Set("Content-Type", "application/wasm")
		}
		files.ServeHTTP(w, r)
	})
}

func documentTitle(title string) string {
	if title == "Body Composition" {
		return title
	}
	return title + " - Body Composition"
}
