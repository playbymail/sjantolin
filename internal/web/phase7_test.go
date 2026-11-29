// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/playbymail/sjantolin/internal/store"
)

func registerAndLogin(t *testing.T, env *testEnv, name, email string, dev bool) (int, *http.Cookie) {
	t.Helper()
	rec := postForm(env.handler, "/register", url.Values{
		"username":   {name},
		"email":      {email},
		"password":   {"secret123"},
		"password_2": {"secret123"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/game" {
		t.Fatalf("register %s failed: status=%d loc=%q", name, rec.Code, rec.Header().Get("Location"))
	}
	var charID int
	if err := env.store.Update(t.Context(), func(tx *store.Tx) error {
		c, err := tx.CharacterByEmail(email)
		if err != nil {
			return err
		}
		charID = c.ID
		if dev {
			if err := tx.SetCharacterDeveloper(c.ID, true); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("lookup/dev %s: %v", name, err)
	}
	if dev {
		// Re-login so the session row has developer=true.
		rec = postForm(env.handler, "/login", url.Values{
			"email":    {email},
			"password": {"secret123"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("re-login dev %s failed: %d", name, rec.Code)
		}
	}
	var sessCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			sessCookie = c
		}
	}
	if sessCookie == nil {
		t.Fatalf("no session cookie for %s", name)
	}
	return charID, sessCookie
}

func TestProfileRoutes(t *testing.T) {
	env := newWebsiteTestEnv(t, func(cfg *Config) {
		cfg.RegisterRateLimit = RateLimitConfig{Limit: 100, Window: 60e9}
		cfg.LoginRateLimit = RateLimitConfig{Limit: 100, Window: 60e9}
	})
	aliceID, aliceCookie := registerAndLogin(t, env, "Alice", "alice@example.com", false)
	_, bobCookie := registerAndLogin(t, env, "Bobby", "bob@example.com", false)
	_, devCookie := registerAndLogin(t, env, "Ecce", "ecce@example.com", true)

	// Grant beta_tester badge to Alice.
	if err := env.store.Update(t.Context(), func(tx *store.Tx) error {
		return tx.GrantBadge(aliceID, "beta_tester", env.now)
	}); err != nil {
		t.Fatal(err)
	}

	// Anonymous view works and does not show Edit Profile or Developer tabs.
	rec := getWithCookies(env.handler, "/profile/alice")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Alice") {
		t.Fatalf("GET /profile/alice anon: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "#edit-profile") || strings.Contains(rec.Body.String(), "#developer") {
		t.Errorf("anon should not see edit/developer tabs")
	}

	// Unknown profile -> 404.
	if rec := getWithCookies(env.handler, "/profile/nobody"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown profile status = %d, want 404", rec.Code)
	}

	// Bob cannot edit Alice's profile -> 403.
	rec = postForm(env.handler, "/profile/alice", url.Values{"bio": {"hacked"}}, bobCookie)
	if rec.Code != http.StatusForbidden {
		t.Errorf("bob edit alice status = %d, want 403", rec.Code)
	}

	// Alice edits her own bio (including raw HTML which goldmark strips), image_url, and title.
	rec = postForm(env.handler, "/profile/alice", url.Values{
		"bio":       {"Hello **world** <script>alert(1)</script>"},
		"image_url": {"https://example.com/a.png"},
		"title":     {"beta_tester"},
	}, aliceCookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/profile/alice" {
		t.Fatalf("alice edit status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	// Invalid javascript: image_url is rejected.
	rec = postForm(env.handler, "/profile/alice", url.Values{
		"bio":       {"x"},
		"image_url": {"javascript:alert(1)"},
		"title":     {""},
	}, aliceCookie)
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "error=") {
		t.Errorf("javascript URL expected error redirect, got status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	// View Alice's profile as dev: bio rendered safely, title shown, developer tools + hits table shown.
	rec = getWithCookies(env.handler, "/profile/alice", devCookie)
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("dev view alice status = %d", rec.Code)
	}
	if !strings.Contains(body, "Alice of the Vanguard") || !strings.Contains(body, "<strong>world</strong>") {
		t.Errorf("expected title and rendered markdown in profile body")
	}
	if strings.Contains(body, "<script>") {
		t.Errorf("raw script tag leaked into profile bio")
	}
	if !strings.Contains(body, "Developer Tools") || !strings.Contains(body, "/ip/198.51.100.10") {
		t.Errorf("expected developer tools and hit IP link")
	}

	// Duplicate email returns ?msg=email_taken.
	rec = postForm(env.handler, "/profile/alice", url.Values{"email": {"bob@example.com"}}, aliceCookie)
	if rec.Header().Get("Location") != "/profile/alice?msg=email_taken" {
		t.Errorf("duplicate email loc = %q", rec.Header().Get("Location"))
	}
}

func TestSettlementRoutesAndGovernance(t *testing.T) {
	env := newWebsiteTestEnv(t, func(cfg *Config) {
		cfg.RegisterRateLimit = RateLimitConfig{Limit: 100, Window: 60e9}
		cfg.LoginRateLimit = RateLimitConfig{Limit: 100, Window: 60e9}
	})
	leaderID, leaderCookie := registerAndLogin(t, env, "Lead", "lead@example.com", false)
	fullID, fullCookie := registerAndLogin(t, env, "Full", "full@example.com", false)
	provID, provCookie := registerAndLogin(t, env, "Prov", "prov@example.com", false)
	_, devCookie := registerAndLogin(t, env, "Ecce", "ecce@example.com", true)

	var settID int
	if err := env.store.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		settID, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "oakwood", Name: "Oakwood", X: 3, Y: 4, Region: "westwood", FounderID: leaderID, Now: env.now,
		})
		if err != nil {
			return err
		}
		if err := tx.JoinSettlement(settID, fullID, false, env.now); err != nil {
			return err
		}
		return tx.JoinSettlement(settID, provID, true, env.now)
	}); err != nil {
		t.Fatal(err)
	}

	// GET settlement page works.
	rec := getWithCookies(env.handler, "/settlements/oakwood", leaderCookie)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Oakwood") {
		t.Fatalf("GET /settlements/oakwood: %d", rec.Code)
	}

	// Non-leader cannot edit settlement -> 403.
	rec = postForm(env.handler, "/settlements/oakwood", url.Values{"name": {"Hacked"}}, fullCookie)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-leader edit status = %d, want 403", rec.Code)
	}

	// Leader edits settlement profile.
	rec = postForm(env.handler, "/settlements/oakwood", url.Values{
		"name":              {"Oakwood"},
		"description":       {"Peaceful *hamlet*"},
		"motto":             {"Grow tall"},
		"leader_title":      {"Elder"},
		"member_title":      {"Villager"},
		"provisional_title": {"Newcomer"},
		"website_url":       {"https://example.com/oakwood"},
		"open":              {"true"},
	}, leaderCookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/settlements/oakwood" {
		t.Fatalf("leader edit status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	// Full member votes for leader.
	rec = postForm(env.handler, "/settlements/oakwood/vote", url.Values{"target_id": {strconv.Itoa(leaderID)}}, fullCookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/settlements/oakwood" {
		t.Fatalf("vote status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	// Leader promotes Prov, then Prov leaves.
	rec = postForm(env.handler, "/settlements/oakwood/promote", url.Values{"target_id": {strconv.Itoa(provID)}}, leaderCookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/settlements/oakwood" {
		t.Fatalf("promote status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	rec = postForm(env.handler, "/settlements/oakwood/leave", url.Values{}, provCookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/settlements/oakwood" {
		t.Fatalf("leave status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	// Dev sees Recent Chat and Developer Tools tabs.
	rec = getWithCookies(env.handler, "/settlements/oakwood", devCookie)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Recent Chat") {
		t.Errorf("dev settlement view missing Recent Chat tab")
	}
}

func TestRankingsAndIPRoutes(t *testing.T) {
	env := newWebsiteTestEnv(t, func(cfg *Config) {
		cfg.RegisterRateLimit = RateLimitConfig{Limit: 100, Window: 60e9}
		cfg.LoginRateLimit = RateLimitConfig{Limit: 100, Window: 60e9}
	})
	_, playerCookie := registerAndLogin(t, env, "Alice", "alice@example.com", false)
	_, devCookie := registerAndLogin(t, env, "Ecce", "ecce@example.com", true)

	// Hit a page as Alice so her IP is tracked.
	_ = getWithCookies(env.handler, "/", playerCookie)

	// /rankings redirects to /rankings/frags.
	rec := getWithCookies(env.handler, "/rankings")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/rankings/frags" {
		t.Fatalf("GET /rankings status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	// Public metrics return 200; dev metrics return 403 for non-dev and 200 for dev.
	for _, metric := range []string{"frags", "kills", "deaths", "revives", "younguns", "oldies", "survival", "favor", "oldtowns", "newtowns", "bigtowns"} {
		if r := getWithCookies(env.handler, "/rankings/"+metric); r.Code != http.StatusOK {
			t.Errorf("GET /rankings/%s status = %d, want 200", metric, r.Code)
		}
	}
	for _, metric := range []string{"active", "alive", "inactive"} {
		if r := getWithCookies(env.handler, "/rankings/"+metric, playerCookie); r.Code != http.StatusForbidden {
			t.Errorf("GET /rankings/%s as non-dev status = %d, want 403", metric, r.Code)
		}
		if r := getWithCookies(env.handler, "/rankings/"+metric, devCookie); r.Code != http.StatusOK {
			t.Errorf("GET /rankings/%s as dev status = %d, want 200", metric, r.Code)
		}
	}
	if r := getWithCookies(env.handler, "/rankings/bogus"); r.Code != http.StatusNotFound {
		t.Errorf("GET /rankings/bogus status = %d, want 404", r.Code)
	}

	// /ip/{ip} rejects non-dev and renders character hit rows for dev.
	if r := getWithCookies(env.handler, "/ip/198.51.100.10", playerCookie); r.Code != http.StatusForbidden {
		t.Errorf("GET /ip non-dev status = %d, want 403", r.Code)
	}
	r := getWithCookies(env.handler, "/ip/198.51.100.10", devCookie)
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "Alice") {
		t.Errorf("GET /ip dev status=%d body missing Alice", r.Code)
	}
}

func TestMapTerrainsAndDevRoutes(t *testing.T) {
	env := newWebsiteTestEnv(t, func(cfg *Config) {
		cfg.RegisterRateLimit = RateLimitConfig{Limit: 100, Window: 60e9}
		cfg.LoginRateLimit = RateLimitConfig{Limit: 100, Window: 60e9}
	})
	_, aliceCookie := registerAndLogin(t, env, "Alice", "alice@example.com", false)
	devID, devCookie := registerAndLogin(t, env, "Ecce", "ecce@example.com", true)

	// /game/map and /game/terrains require login and render 200.
	if r := getWithCookies(env.handler, "/game/map"); r.Code != http.StatusSeeOther {
		t.Errorf("anon /game/map status = %d, want 303", r.Code)
	}
	if r := getWithCookies(env.handler, "/game/map", aliceCookie); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "map-table large") {
		t.Errorf("player /game/map failed: %d", r.Code)
	}
	if r := getWithCookies(env.handler, "/game/terrains", aliceCookie); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "grassland_1") {
		t.Errorf("player /game/terrains failed: %d", r.Code)
	}

	// Non-dev cannot access /game/dev or any dev POST.
	if r := getWithCookies(env.handler, "/game/dev", aliceCookie); r.Code != http.StatusForbidden {
		t.Errorf("non-dev /game/dev status = %d, want 403", r.Code)
	}
	if r := postForm(env.handler, "/game/dev/replenish-ap", url.Values{}, aliceCookie); r.Code != http.StatusForbidden {
		t.Errorf("non-dev replenish-ap status = %d, want 403", r.Code)
	}

	// Dev GET /game/dev and all dev POST endpoints.
	if r := getWithCookies(env.handler, "/game/dev", devCookie); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "Map Editor") {
		t.Fatalf("dev /game/dev failed: %d", r.Code)
	}

	for _, tc := range []struct {
		path string
		form url.Values
		loc  string
	}{
		{"/game/dev/daze", url.Values{}, "/game/dev"},
		{"/game/dev/replenish-hp", url.Values{}, "/game/dev"},
		{"/game/dev/replenish-ap", url.Values{}, "/game/dev"},
		{"/game/dev/announce", url.Values{"text": {"Server test!"}}, "/game/dev"},
		{"/game/dev/materialize", url.Values{"item": {"stone"}, "quantity": {"3"}}, "/game/dev"},
		{"/game/dev/teleport-to-coords", url.Values{"x": {"3"}, "y": {"4"}}, "/game"},
		{"/game/dev/paint", url.Values{"terrain": {"forest_1"}, "region": {"westwood"}}, "/game/dev"},
		{"/game/dev/spawn", url.Values{"creature": {"boar"}}, "/game/dev"},
		{"/game/dev/construct", url.Values{"building": {"hut"}}, "/game"},
		{"/game/dev/destroy", url.Values{}, "/game/dev"},
		{"/game/dev/teleport-to-character", url.Values{"target_name": {"Alice"}}, "/game"},
		{"/game/dev/teleport-to-random-tile", url.Values{}, "/game"},
		{"/game/dev/ban/alice", url.Values{}, "/profile/alice"},
		{"/game/dev/unban/alice", url.Values{}, "/profile/alice"},
	} {
		r := postForm(env.handler, tc.path, tc.form, devCookie)
		if r.Code != http.StatusSeeOther || r.Header().Get("Location") != tc.loc {
			t.Errorf("POST %s -> status=%d loc=%q, want 303 %q", tc.path, r.Code, r.Header().Get("Location"), tc.loc)
		}
	}

	// Possess Alice and unpossess back to Ecce.
	r := postForm(env.handler, "/game/dev/possess", url.Values{"target_name": {"Alice"}}, devCookie)
	if r.Code != http.StatusSeeOther || r.Header().Get("Location") != "/game" {
		t.Fatalf("possess status=%d loc=%q", r.Code, r.Header().Get("Location"))
	}
	// /game/dev should now show Unpossess button.
	r = getWithCookies(env.handler, "/game/dev", devCookie)
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "/game/dev/unpossess") {
		t.Errorf("expected Unpossess button while possessing")
	}
	r = postForm(env.handler, "/game/dev/unpossess", url.Values{}, devCookie)
	if r.Code != http.StatusSeeOther || r.Header().Get("Location") != "/game" {
		t.Fatalf("unpossess status=%d loc=%q", r.Code, r.Header().Get("Location"))
	}
	// Verify session restored to devID.
	if err := env.store.View(t.Context(), func(tx *store.Tx) error {
		sess, err := tx.SessionByTokenHash(hashSessionToken(devCookie.Value), env.now)
		if err != nil {
			return err
		}
		if sess.CharacterID != devID || sess.PossessorID != 0 {
			t.Errorf("session after unpossess = %+v, want charID=%d possessor=0", sess, devID)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Remove Alice.
	r = postForm(env.handler, "/game/dev/remove-player/alice", url.Values{}, devCookie)
	if r.Code != http.StatusSeeOther || r.Header().Get("Location") != "/rankings/younguns" {
		t.Errorf("remove-player status=%d loc=%q", r.Code, r.Header().Get("Location"))
	}
}

func TestManageAppRoutes(t *testing.T) {
	env := newWebsiteTestEnv(t, func(cfg *Config) {
		cfg.RegisterRateLimit = RateLimitConfig{Limit: 100, Window: 60e9}
		cfg.LoginRateLimit = RateLimitConfig{Limit: 100, Window: 60e9}
	})
	_, aliceCookie := registerAndLogin(t, env, "Alice", "alice@example.com", false)
	_, devCookie := registerAndLogin(t, env, "Ecce", "ecce@example.com", true)

	// Non-dev gets 403 on all manage routes.
	for _, p := range []string{"/manage", "/manage/map", "/manage/api/map", "/manage/api/map/metadata", "/manage/api/map.tsv", "/manage/allchat"} {
		if r := getWithCookies(env.handler, p, aliceCookie); r.Code != http.StatusForbidden {
			t.Errorf("GET %s non-dev status = %d, want 403", p, r.Code)
		}
	}

	// GET /manage redirects to /manage/map.
	if r := getWithCookies(env.handler, "/manage", devCookie); r.Code != http.StatusSeeOther || r.Header().Get("Location") != "/manage/map" {
		t.Errorf("GET /manage status=%d loc=%q", r.Code, r.Header().Get("Location"))
	}

	// GET /manage/map renders HTML with defaultTerrain.
	if r := getWithCookies(env.handler, "/manage/map", devCookie); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "sea_deep") {
		t.Errorf("GET /manage/map failed: %d", r.Code)
	}

	// GET /manage/api/map returns non-default tiles.
	r := getWithCookies(env.handler, "/manage/api/map", devCookie)
	if r.Code != http.StatusOK {
		t.Fatalf("GET /manage/api/map status = %d", r.Code)
	}
	var tiles []manageAPITile
	if err := json.Unmarshal(r.Body.Bytes(), &tiles); err != nil {
		t.Fatalf("decode /manage/api/map: %v", err)
	}
	if len(tiles) != 2 {
		t.Errorf("len(tiles) = %d, want 2 non-default seeded tiles", len(tiles))
	}

	// POST /manage/api/map creates new tile (201), then updates existing tile (204).
	r = postForm(env.handler, "/manage/api/map", url.Values{"x": {"10"}, "y": {"11"}, "terrain": {"grassland_1"}, "region": {"westwood"}}, devCookie)
	if r.Code != http.StatusCreated {
		t.Errorf("POST /manage/api/map create status = %d, want 201", r.Code)
	}
	r = postForm(env.handler, "/manage/api/map", url.Values{"x": {"10"}, "y": {"11"}, "terrain": {"forest_1"}}, devCookie)
	if r.Code != http.StatusNoContent {
		t.Errorf("POST /manage/api/map update status = %d, want 204", r.Code)
	}

	// POST /manage/api/map also accepts JSON body.
	jsonReq := httptest.NewRequest(http.MethodPost, "/manage/api/map", strings.NewReader(`{"x":12,"y":13,"terrain":"dirt","region":"westwood"}`))
	jsonReq.Header.Set("Content-Type", "application/json")
	jsonReq.AddCookie(devCookie)
	jsonRec := httptest.NewRecorder()
	env.handler.ServeHTTP(jsonRec, jsonReq)
	if jsonRec.Code != http.StatusCreated {
		t.Errorf("POST /manage/api/map JSON status = %d, want 201", jsonRec.Code)
	}

	// GET /manage/api/map/metadata returns terrains, regions, settlements.
	r = getWithCookies(env.handler, "/manage/api/map/metadata", devCookie)
	if r.Code != http.StatusOK {
		t.Fatalf("metadata status = %d", r.Code)
	}
	var meta manageAPIMetadata
	if err := json.Unmarshal(r.Body.Bytes(), &meta); err != nil {
		t.Fatalf("decode metadata: %v", err)
	}
	if len(meta.Terrains) == 0 || len(meta.Regions) == 0 {
		t.Errorf("metadata missing terrains/regions")
	}

	// GET /manage/api/map.tsv exports TSV.
	r = getWithCookies(env.handler, "/manage/api/map.tsv", devCookie)
	if r.Code != http.StatusOK || !strings.HasPrefix(r.Body.String(), "X\tY\tRegion\tTerrain\n") || !strings.Contains(r.Body.String(), "10\t11\twestwood\tforest_1") {
		t.Errorf("map.tsv unexpected: status=%d body=%q", r.Code, r.Body.String())
	}

	// Send a social chat message and verify /manage/allchat shows it.
	_ = postForm(env.handler, "/game/chat", url.Values{"text": {"hello audit log"}}, aliceCookie)
	r = getWithCookies(env.handler, "/manage/allchat", devCookie)
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "hello audit log") {
		t.Errorf("allchat unexpected: status=%d", r.Code)
	}

	// Static /manage/map.js still served properly alongside literal /manage/map!
	if r := getWithCookies(env.handler, "/manage/map.js"); r.Code != http.StatusOK {
		t.Errorf("GET /manage/map.js status = %d, want 200", r.Code)
	}
}
