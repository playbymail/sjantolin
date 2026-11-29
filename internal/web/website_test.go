// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
	"golang.org/x/crypto/bcrypt"
)

type testEnv struct {
	handler http.Handler
	store   *store.Store
	data    *data.Data
	now     time.Time
}

func newWebsiteTestEnv(t *testing.T, opts ...func(*Config)) *testEnv {
	t.Helper()
	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.InitSchema(t.Context()); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}

	env := &testEnv{
		store: st,
		data:  d,
		now:   time.Date(2026, 6, 15, 14, 30, 0, 0, time.UTC),
	}

	// Seed a few tiles so wandering spawns always work.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(0, 0, 0, "sea_deep", ""); err != nil {
			return err
		}
		if err := tx.UpsertTile(3, 4, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		return tx.UpsertTile(5, 6, 0, "forest_1", "westwood")
	})
	if err != nil {
		t.Fatalf("seed tiles: %v", err)
	}

	cfg := Config{
		Store:      st,
		Data:       d,
		Clock:      func() time.Time { return env.now },
		Rand:       game.NewRand(1234),
		BcryptCost: bcrypt.MinCost,
	}
	for _, fn := range opts {
		fn(&cfg)
	}
	h, err := NewHandler(cfg)
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	env.handler = h
	return env
}

func postForm(h http.Handler, path string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = "198.51.100.10:12345"
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func getWithCookies(h http.Handler, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = "198.51.100.10:12345"
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRenderMarkdownSanitizesHTML(t *testing.T) {
	out, err := RenderMarkdown("**bold** ~~old~~\nline2\n<script>alert(1)</script>")
	if err != nil {
		t.Fatalf("RenderMarkdown: %v", err)
	}
	s := string(out)
	if !strings.Contains(s, "<strong>bold</strong>") {
		t.Errorf("missing bold: %s", s)
	}
	if !strings.Contains(s, "<del>old</del>") {
		t.Errorf("missing GFM strikethrough: %s", s)
	}
	if !strings.Contains(s, "<br>") {
		t.Errorf("missing hard wrap <br>: %s", s)
	}
	if strings.Contains(s, "<script>") {
		t.Errorf("raw script tag was not omitted: %s", s)
	}
}

func TestPublicWebsitePages(t *testing.T) {
	env := newWebsiteTestEnv(t)

	// Add an open settlement and a founder so home stats & selector populate.
	err := env.store.Update(t.Context(), func(tx *store.Tx) error {
		founderID, err := tx.CreateCharacter(store.NewCharacter{
			Slug: "ecce", Name: "Ecce", Email: "ecce@example.com", X: 3, Y: 4, Now: env.now,
		})
		if err != nil {
			return err
		}
		sID, err := tx.CreateSettlement(store.NewSettlement{
			Slug: "oakvale", Name: "Oakvale", X: 3, Y: 4, Region: "westwood", FounderID: founderID, Now: env.now,
		})
		if err != nil {
			return err
		}
		return tx.SetSettlementOpen(sID, true)
	})
	if err != nil {
		t.Fatalf("seed settlement: %v", err)
	}

	cases := []struct {
		path     string
		contains []string
	}{
		{"/", []string{
			"Shintolin",
			"Create Your Character",
			"Oakvale",
			"Ecce",
			"September 12th, 2017",
			"2026-06-15 14:30:00 [2:30 PM]",
		}},
		{"/?settlement=oakvale", []string{
			`selected>Oakvale</option>`,
		}},
		{"/?msg=name_taken", []string{
			"Username is already taken",
		}},
		{"/updates", []string{
			"Release Notes",
			"September 12th, 2017",
			"March 16th, 2009",
		}},
		{"/faq", []string{
			"Frequently Asked Questions",
			"What is AP?",
			"Who made Shintolin?",
		}},
		{"/discord", []string{
			"Discord",
			"https://discord.gg/ZKTSKne",
			"discordapp.com/widget",
		}},
		{"/sotg/2015-07-17", []string{
			"State of the Game",
			"July 2015",
			"Launch Retrospective",
		}},
		{"/login", []string{
			"Login to Shintolin",
			`action="/login"`,
			"/reset-password",
		}},
		{"/login?msg=bad_pw", []string{
			"Incorrect email address or password.",
		}},
		{"/reset-password", []string{
			"Coming Soon!",
		}},
	}

	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			rec := getWithCookies(env.handler, tc.path)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s: status = %d, want 200", tc.path, rec.Code)
			}
			body := rec.Body.String()
			for _, want := range tc.contains {
				if !strings.Contains(body, want) {
					t.Errorf("GET %s: body missing %q", tc.path, want)
				}
			}
			// No legacy reCAPTCHA or third-party Drip script.
			if strings.Contains(body, "getdrip.com") || strings.Contains(body, "g-recaptcha") {
				t.Errorf("GET %s: unexpected legacy third-party script/widget", tc.path)
			}
		})
	}

	// Unknown path must 404 (not fall through to home).
	rec := getWithCookies(env.handler, "/does-not-exist")
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /does-not-exist: status = %d, want 404", rec.Code)
	}
}

func TestAccountLifecycleRegisterLoginLogoutAndHits(t *testing.T) {
	env := newWebsiteTestEnv(t)

	// Unauthenticated /game redirects to /login.
	rec := getWithCookies(env.handler, "/game")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("unauth GET /game = %d %q, want 303 /login", rec.Code, rec.Header().Get("Location"))
	}

	// Register with mismatched passwords redirects with ?msg=pw_not_match.
	rec = postForm(env.handler, "/register", url.Values{
		"username":   {"Alice"},
		"email":      {"alice@example.com"},
		"password":   {"secret"},
		"password_2": {"other"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/?msg=pw_not_match" {
		t.Fatalf("mismatch register = %d %q, want 303 /?msg=pw_not_match", rec.Code, rec.Header().Get("Location"))
	}

	// Valid registration creates character, logs in, sets cookie, redirects to /game.
	rec = postForm(env.handler, "/register", url.Values{
		"username":   {"Alice"},
		"email":      {"alice@example.com"},
		"password":   {"secret"},
		"password_2": {"secret"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/game" {
		t.Fatalf("valid register = %d %q, want 303 /game", rec.Code, rec.Header().Get("Location"))
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != sessionCookieName || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected session cookies: %+v", cookies)
	}
	sessCookie := cookies[0]

	// Logged-in GET /game succeeds and tracks a hit.
	rec = getWithCookies(env.handler, "/game", sessCookie)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Alice") {
		t.Fatalf("auth GET /game = %d, missing Alice", rec.Code)
	}

	// Logged-in GET / shows Play as Alice and POST logout form.
	rec = getWithCookies(env.handler, "/", sessCookie)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Play as Alice") || !strings.Contains(rec.Body.String(), `action="/logout"`) {
		t.Fatalf("auth GET / missing Play as Alice or logout form")
	}

	// Logged-in GET /discord shows Return to Game navbar and username in widget URL.
	rec = getWithCookies(env.handler, "/discord", sessCookie)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Return to Game") || !strings.Contains(rec.Body.String(), "username=Alice") {
		t.Fatalf("auth GET /discord missing Return to Game or username=Alice")
	}

	// Static asset request should NOT increment hits.
	rec = getWithCookies(env.handler, "/css/default.css", sessCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /css/default.css = %d", rec.Code)
	}

	// Verify hits == 3 (/game, /, /discord) for 198.51.100.10.
	err := env.store.View(t.Context(), func(tx *store.Tx) error {
		hits, err := tx.HitsByIP("198.51.100.10")
		if err != nil {
			return err
		}
		if len(hits) != 1 || hits[0].Hits != 3 || hits[0].DateKey != "2026-06-15" {
			t.Errorf("hits = %+v, want 1 row with hits=3 date=2026-06-15", hits)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("HitsByIP: %v", err)
	}

	// GET /logout must be rejected (state-changing endpoint is POST only).
	rec = getWithCookies(env.handler, "/logout", sessCookie)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /logout = %d, want 405", rec.Code)
	}

	// POST /logout destroys session and clears cookie.
	rec = postForm(env.handler, "/logout", nil, sessCookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("POST /logout = %d %q, want 303 /", rec.Code, rec.Header().Get("Location"))
	}

	// Reusing the old cookie no longer authenticates.
	rec = getWithCookies(env.handler, "/game", sessCookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("after logout GET /game with old cookie = %d %q, want 303 /login", rec.Code, rec.Header().Get("Location"))
	}

	// Bad login redirects to /login?msg=bad_pw.
	rec = postForm(env.handler, "/login", url.Values{
		"email":    {"alice@example.com"},
		"password": {"wrong"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?msg=bad_pw" {
		t.Fatalf("bad login = %d %q, want 303 /login?msg=bad_pw", rec.Code, rec.Header().Get("Location"))
	}

	// Valid login creates a new session and redirects to /game.
	rec = postForm(env.handler, "/login", url.Values{
		"email":    {"alice@example.com"},
		"password": {"secret"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/game" {
		t.Fatalf("valid login = %d %q, want 303 /game", rec.Code, rec.Header().Get("Location"))
	}
	newCookies := rec.Result().Cookies()
	if len(newCookies) != 1 || newCookies[0].Value == sessCookie.Value {
		t.Fatalf("expected fresh session token on re-login")
	}
	rec = getWithCookies(env.handler, "/game", newCookies[0])
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Alice") {
		t.Fatalf("after re-login GET /game = %d", rec.Code)
	}
}

func TestTrackHitsSkipsPossessionAndRespectsTrustProxy(t *testing.T) {
	env := newWebsiteTestEnv(t, func(cfg *Config) {
		cfg.TrustProxy = true
	})

	var devID, victimID int
	rawToken, tokenHash, err := generateSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	err = env.store.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		devID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "dev", Name: "Dev", Email: "dev@example.com", Now: env.now,
		})
		if err != nil {
			return err
		}
		victimID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "victim", Name: "Victim", Email: "victim@example.com", Now: env.now,
		})
		if err != nil {
			return err
		}
		return tx.CreateSession(store.Session{
			TokenHash:   tokenHash,
			CharacterID: victimID,
			PossessorID: devID,
			Developer:   true,
			Created:     env.now,
			Expires:     env.now.Add(time.Hour),
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/faq", nil)
	req.RemoteAddr = "127.0.0.1:9999"
	req.Header.Set("X-Forwarded-For", "203.0.113.5, 10.0.0.1")
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: rawToken})
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /faq = %d, want 200", rec.Code)
	}

	// Possessed session must NOT record hits.
	err = env.store.View(t.Context(), func(tx *store.Tx) error {
		hits, err := tx.HitsByIP("203.0.113.5")
		if err != nil {
			return err
		}
		if len(hits) != 0 {
			t.Errorf("expected 0 hits while possessed, got %+v", hits)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// End possession; now hits should record under X-Forwarded-For IP.
	err = env.store.Update(t.Context(), func(tx *store.Tx) error {
		return tx.UpdateSessionCharacter(tokenHash, devID, 0)
	})
	if err != nil {
		t.Fatal(err)
	}

	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /faq = %d, want 200", rec.Code)
	}
	err = env.store.View(t.Context(), func(tx *store.Tx) error {
		hits, err := tx.HitsByIP("203.0.113.5")
		if err != nil {
			return err
		}
		if len(hits) != 1 || hits[0].CharacterID != devID || hits[0].Hits != 1 {
			t.Errorf("hits = %+v, want 1 hit for devID=%d at 203.0.113.5", hits, devID)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRateLimitingAndSecureCookie(t *testing.T) {
	env := newWebsiteTestEnv(t, func(cfg *Config) {
		cfg.TrustProxy = true
		cfg.LoginRateLimit = RateLimitConfig{Limit: 2, Window: 10 * time.Minute}
		cfg.RegisterRateLimit = RateLimitConfig{Limit: 1, Window: 10 * time.Minute}
	})

	// First 2 login attempts pass rate limit (redirect bad_pw); 3rd gets 429.
	for i := range 2 {
		rec := postForm(env.handler, "/login", url.Values{"email": {"x@example.com"}, "password": {"bad"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("attempt %d: status = %d, want 303", i+1, rec.Code)
		}
	}
	rec := postForm(env.handler, "/login", url.Values{"email": {"x@example.com"}, "password": {"bad"}})
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("3rd login attempt: status = %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Error("expected Retry-After header on 429")
	}

	// Advance clock past window -> allowed again.
	env.now = env.now.Add(11 * time.Minute)
	rec = postForm(env.handler, "/login", url.Values{"email": {"x@example.com"}, "password": {"bad"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("after window login: status = %d, want 303", rec.Code)
	}

	// Register behind HTTPS proxy sets Secure cookie and throttles 2nd attempt.
	req := httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(url.Values{
		"username":   {"SecureUser"},
		"email":      {"secure@example.com"},
		"password":   {"pw"},
		"password_2": {"pw"},
	}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-For", "198.51.100.77")
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/game" {
		t.Fatalf("https register = %d %q, want 303 /game", rec.Code, rec.Header().Get("Location"))
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure {
		t.Errorf("expected Secure cookie behind https proxy, got %+v", cookies)
	}

	// 2nd register from same X-Forwarded-For IP gets 429.
	req2 := httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(url.Values{
		"username":   {"SecondUser"},
		"email":      {"second@example.com"},
		"password":   {"pw"},
		"password_2": {"pw"},
	}.Encode()))
	req2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req2.Header.Set("X-Forwarded-For", "198.51.100.77")
	rec2 := httptest.NewRecorder()
	env.handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Errorf("2nd register = %d, want 429", rec2.Code)
	}
}

func TestCrossOriginProtectionRejectsCrossSitePost(t *testing.T) {
	env := newWebsiteTestEnv(t)

	for _, path := range []string{"/login", "/register", "/logout"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, path, nil)
			req.Header.Set("Sec-Fetch-Site", "cross-site")
			req.Header.Set("Origin", "https://evil.example")
			rec := httptest.NewRecorder()
			env.handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("cross-site POST %s: status = %d, want 403", path, rec.Code)
			}
		})
	}
}
