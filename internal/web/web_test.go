// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	h, err := NewHandler(Config{})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	return h
}

func TestStaticFiles(t *testing.T) {
	h := newTestHandler(t)
	for _, tc := range []struct {
		path        string
		contentType string
		contains    string
	}{
		{"/healthz", "text/plain", "ok"},
		{"/css/default.css", "text/css", "Freckle Face"},
		{"/css/apps/website.css", "text/css", "body#home"},
		{"/css/apps/page.css", "text/css", ".rankings"},
		{"/game/css/game.css", "text/css", ".locationbox"},
		{"/game/css/game2.css", "text/css", ".statsbox-top"},
		{"/game/css/tiles.css", "text/css", ".tile-grass"},
		{"/favicon.ico", "image/", ""},
		{"/game/favicon.ico", "image/", ""},
		{"/manage/favicon.ico", "image/", ""},
		{"/pbbgsite-b95d8094.txt", "text/plain", ""},
		{"/tiles/p_grass.jpg", "image/jpeg", ""},
		{"/images/cave_art.jpg", "image/jpeg", ""},
		{"/js/game.js", "text/javascript", ""},
		{"/js/lib/jquery-2.1.4.min.js", "text/javascript", ""},
		{"/manage/map.js", "text/javascript", ""},
		{"/manage/map.css", "text/css", ""},
		{"/flipclock/flipclock.css", "text/css", ""},
		{"/bootstrap-3.3.5-dist/css/bootstrap.min.css", "text/css", ""},
		{"/fonts/freckle-face-v4-latin/freckle-face-v4-latin-regular.woff", "", ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if tc.contentType != "" {
				if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, tc.contentType) {
					t.Errorf("Content-Type = %q, want prefix %q", got, tc.contentType)
				}
			}
			if rec.Body.Len() == 0 {
				t.Error("empty body")
			}
			if tc.contains != "" && !strings.Contains(rec.Body.String(), tc.contains) {
				t.Errorf("body does not contain %q", tc.contains)
			}
		})
	}
}

// Every url(...) referenced in the compiled stylesheets must be served.
func TestStylesheetAssetsExist(t *testing.T) {
	h := newTestHandler(t)
	urlRe := regexp.MustCompile(`url\(['"]?(/[^'")]+)['"]?\)`)

	found := 0
	err := fs.WalkDir(static, "static/css", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".css") {
			return err
		}
		css, err := static.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range urlRe.FindAllStringSubmatch(string(css), -1) {
			found++
			assetURL := m[1]
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, assetURL, nil))
			if rec.Code != http.StatusOK {
				t.Errorf("%s references %s: status = %d, want 200", p, assetURL, rec.Code)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found == 0 {
		t.Error("no url() references found in compiled CSS; the test is not checking anything")
	}
}

func TestNotServed(t *testing.T) {
	h := newTestHandler(t)
	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/tiles/", http.StatusNotFound},
		{http.MethodGet, "/tiles", http.StatusNotFound},
		{http.MethodGet, "/images/", http.StatusNotFound},
		{http.MethodGet, "/images/missing.jpg", http.StatusNotFound},
		{http.MethodGet, "/js/", http.StatusNotFound},
		{http.MethodGet, "/js/lib/", http.StatusNotFound},
		{http.MethodGet, "/fonts/", http.StatusNotFound},
		{http.MethodGet, "/bootstrap-3.3.5-dist/", http.StatusNotFound},
		{http.MethodGet, "/bootstrap-3.3.5-dist/css/", http.StatusNotFound},
		{http.MethodGet, "/static/css/default.css", http.StatusNotFound},
		{http.MethodGet, "/web.go", http.StatusNotFound},
		{http.MethodPost, "/css/default.css", http.StatusMethodNotAllowed},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}
