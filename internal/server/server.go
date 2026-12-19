// Package server assembles the HTTP surface: the reader UI, the modern API,
// the Google Reader facade, and health endpoints.
package server

import (
	"context"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/arenzana/correspondent/internal/api"
	"github.com/arenzana/correspondent/internal/greader"
	"github.com/arenzana/correspondent/internal/store"
)

// cspFor returns the page policy. With the image proxy on, images can only
// come from this server, so no page can make the browser contact a third
// party; without it, article images load from anywhere.
func cspFor(proxied bool) string {
	img := "img-src * data: blob:"
	if proxied {
		img = "img-src 'self' data: blob:"
	}
	return "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
		img + "; media-src * blob:; font-src 'self'; connect-src 'self'; " +
		"frame-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'"
}

// New assembles the server. images serves /img/ (nil: the proxy is off).
func New(st *store.Store, a *api.API, g *greader.Server, images http.Handler, ui fs.FS, secure bool) http.Handler {
	mux := http.NewServeMux()
	if images != nil {
		mux.Handle("GET /img/", images)
	}
	mux.Handle("/api/v1/", a.Handler())
	mux.Handle("/mcp", a.MCPHandler())
	// Reeder's base URL is the literal /api/greader.php; route the whole suffix.
	mux.Handle(greader.Prefix, g)
	mux.Handle(greader.Prefix+"/", g)
	mux.HandleFunc("GET /live", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := st.Ping(ctx); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /manifest.webmanifest", a.Manifest)
	mux.HandleFunc("GET /privacy", a.Privacy)
	mux.Handle("/", spa(ui))
	return headers(mux, cspFor(images != nil), secure)
}

func headers(next http.Handler, csp string, secure bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(self), payment=(), usb=(), interest-cohort=()")
		if secure {
			h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		}
		// Images set their own, stricter policy.
		if !strings.HasPrefix(r.URL.Path, greader.Prefix) && !strings.HasPrefix(r.URL.Path, "/img/") {
			h.Set("Content-Security-Policy", csp)
			h.Set("X-Frame-Options", "DENY")
		}
		next.ServeHTTP(w, r)
	})
}

// spa serves built assets, falling back to index.html for client routes.
func spa(ui fs.FS) http.Handler {
	files := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(ui, p); err != nil {
			r.URL.Path = "/"
			p = "index.html"
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}
