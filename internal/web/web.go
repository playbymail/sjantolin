// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package web serves Sjantolin over HTTP: handlers, templates, and static files.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// static holds the compiled CSS and public assets originally served by Express
// from apps/assets/stylus/ and apps/assets/public/.
//
//go:embed static
var static embed.FS

// Config holds what the HTTP handlers need.
type Config struct {
	// TrustProxy makes the server take the client's address and scheme from
	// X-Forwarded-For and X-Forwarded-Proto. Set it only behind a reverse
	// proxy that sets them, or any client can spoof them.
	TrustProxy bool
}

// NewHandler returns the HTTP handler for the site.
//
// URLs preserve the paths served by the CoffeeScript Express apps
// (apps/website/app.coffee, apps/game/app.coffee, and apps/manage/app.coffee)
// so stylesheets, fonts, scripts, and tile images load unchanged.
//
// Coffee: apps/website/app.coffee
// Coffee: apps/game/app.coffee
// Coffee: apps/manage/app.coffee
func NewHandler(_ Config) (http.Handler, error) {
	files, err := fs.Sub(static, "static")
	if err != nil {
		return nil, err
	}
	fileServer := noDirFileServer(files)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz)

	// Website CSS (apps/website/app.coffee).
	mux.Handle("GET /css/default.css", serveFixedFile(files, "css/default.css"))
	mux.Handle("GET /css/apps/website.css", serveFixedFile(files, "css/apps/website.css"))
	mux.Handle("GET /css/apps/page.css", serveFixedFile(files, "css/apps/page.css"))

	// Game CSS (apps/game/app.coffee mounted at /game).
	mux.Handle("GET /game/css/game.css", serveFixedFile(files, "css/game.css"))
	mux.Handle("GET /game/css/game2.css", serveFixedFile(files, "css/game2.css"))
	mux.Handle("GET /game/css/tiles.css", serveFixedFile(files, "css/tiles.css"))

	// Favicons mounted on each Express sub-app.
	favicon := serveFixedFile(files, "favicon.ico")
	mux.Handle("GET /favicon.ico", favicon)
	mux.Handle("GET /game/favicon.ico", favicon)
	mux.Handle("GET /manage/favicon.ico", favicon)

	// Public static assets (apps/assets/public/).
	mux.Handle("GET /pbbgsite-b95d8094.txt", serveFixedFile(files, "pbbgsite-b95d8094.txt"))
	mux.Handle("GET /tiles/{file}", fileServer)
	mux.Handle("GET /images/{file}", fileServer)
	mux.Handle("GET /manage/{file}", fileServer)
	mux.Handle("GET /flipclock/{file}", fileServer)
	mux.Handle("GET /js/{path...}", fileServer)
	mux.Handle("GET /fonts/{path...}", fileServer)
	mux.Handle("GET /bootstrap-3.3.5-dist/{path...}", fileServer)

	return http.NewCrossOriginProtection().Handler(mux), nil
}

// healthz reports that the server is up.
func healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

// serveFixedFile serves a single named file from fsys without exposing other paths.
func serveFixedFile(fsys fs.FS, name string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, fsys, name)
	})
}

// noDirFileServer serves regular files from fsys and answers 404 for
// directories so directory listings are never rendered.
func noDirFileServer(fsys fs.FS) http.Handler {
	server := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if clean == "" || strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		info, err := fs.Stat(fsys, clean)
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		server.ServeHTTP(w, r)
	})
}
