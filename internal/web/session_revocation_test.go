// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

func sessionTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return newWebsiteTestEnv(t, func(cfg *Config) {
		cfg.RegisterRateLimit = RateLimitConfig{Limit: 100, Window: 60e9}
		cfg.LoginRateLimit = RateLimitConfig{Limit: 100, Window: 60e9}
	})
}

// loginCookie logs in again with the given credentials and returns the new session cookie.
func loginCookie(t *testing.T, env *testEnv, email, password string) *http.Cookie {
	t.Helper()
	rec := postForm(env.handler, "/login", url.Values{"email": {email}, "password": {password}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/game" {
		t.Fatalf("login %s: status=%d loc=%q", email, rec.Code, rec.Header().Get("Location"))
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			return c
		}
	}
	t.Fatalf("login %s: no session cookie", email)
	return nil
}

func adminUpdate(t *testing.T, env *testEnv, fn func(tx *store.Tx) error) {
	t.Helper()
	if err := env.store.Update(t.Context(), fn); err != nil {
		t.Fatalf("admin update: %v", err)
	}
}

// Issue #1: revoking developer status must take effect on sessions that are
// already logged in.
func TestUnsetDevRevokesLiveSession(t *testing.T) {
	env := sessionTestEnv(t)
	_, devCookie := registerAndLogin(t, env, "Wanda", "wanda@example.com", true)

	if rec := getWithCookies(env.handler, "/game/dev", devCookie); rec.Code != http.StatusOK {
		t.Fatalf("GET /game/dev before revoke: status %d, want 200", rec.Code)
	}

	adminUpdate(t, env, func(tx *store.Tx) error {
		_, err := game.AdminSetDeveloper(tx, "Wanda", false)
		return err
	})

	if rec := getWithCookies(env.handler, "/game/dev", devCookie); rec.Code != http.StatusForbidden {
		t.Errorf("GET /game/dev after revoke: status %d, want 403", rec.Code)
	}
	if rec := postForm(env.handler, "/game/dev/replenish-ap", url.Values{}, devCookie); rec.Code != http.StatusForbidden {
		t.Errorf("POST /game/dev/replenish-ap after revoke: status %d, want 403", rec.Code)
	}
	// The player stays logged in; only the dev powers are gone.
	if rec := getWithCookies(env.handler, "/game", devCookie); rec.Code != http.StatusOK {
		t.Errorf("GET /game after revoke: status %d, want 200", rec.Code)
	}

	// Granting again also applies to the live session.
	adminUpdate(t, env, func(tx *store.Tx) error {
		_, err := game.AdminSetDeveloper(tx, "Wanda", true)
		return err
	})
	if rec := getWithCookies(env.handler, "/game/dev", devCookie); rec.Code != http.StatusOK {
		t.Errorf("GET /game/dev after re-grant: status %d, want 200", rec.Code)
	}
}

// Revoking a developer who is possessing someone ends the possession, so the
// session cannot keep acting as the possessed player.
func TestUnsetDevEndsPossession(t *testing.T) {
	env := sessionTestEnv(t)
	devID, devCookie := registerAndLogin(t, env, "Wanda", "wanda@example.com", true)
	xenaID, _ := registerAndLogin(t, env, "Xena", "xena@example.com", false)

	rec := postForm(env.handler, "/game/dev/possess", url.Values{"target_name": {"Xena"}}, devCookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/game" {
		t.Fatalf("possess: status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	adminUpdate(t, env, func(tx *store.Tx) error {
		_, err := game.AdminSetDeveloper(tx, "Wanda", false)
		return err
	})

	var sess *store.Session
	if err := env.store.View(t.Context(), func(tx *store.Tx) error {
		var err error
		sess, err = tx.SessionByTokenHash(hashSessionToken(devCookie.Value), env.now)
		return err
	}); err != nil {
		t.Fatalf("session after revoke: %v (want it returned to Wanda, not deleted)", err)
	}
	if sess.CharacterID != devID || sess.PossessorID != 0 || sess.Developer {
		t.Errorf("session after revoke = {char %d, possessor %d, dev %v}, want {char %d (not Xena %d), possessor 0, dev false}",
			sess.CharacterID, sess.PossessorID, sess.Developer, devID, xenaID)
	}
}

// An admin password reset logs the player out of every session.
func TestAdminChangePasswordEndsSessions(t *testing.T) {
	env := sessionTestEnv(t)
	_, cookie1 := registerAndLogin(t, env, "Wanda", "wanda@example.com", true)
	cookie2 := loginCookie(t, env, "wanda@example.com", "secret123")

	adminUpdate(t, env, func(tx *store.Tx) error {
		_, err := game.AdminChangePassword(tx, "Wanda", "newpass99", bcrypt.MinCost)
		return err
	})

	for i, c := range []*http.Cookie{cookie1, cookie2} {
		if rec := getWithCookies(env.handler, "/game", c); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
			t.Errorf("session %d after password change: status=%d loc=%q, want redirect to /login", i+1, rec.Code, rec.Header().Get("Location"))
		}
		if rec := getWithCookies(env.handler, "/game/dev", c); rec.Code == http.StatusOK {
			t.Errorf("session %d after password change still reaches /game/dev", i+1)
		}
	}
	loginCookie(t, env, "wanda@example.com", "newpass99")
}

// A player changing their own password stays logged in on the browser they
// used, and every other session is logged out.
func TestProfilePasswordChangeKeepsCurrentSession(t *testing.T) {
	env := sessionTestEnv(t)
	_, current := registerAndLogin(t, env, "Wanda", "wanda@example.com", false)
	other := loginCookie(t, env, "wanda@example.com", "secret123")

	rec := postForm(env.handler, "/profile/wanda", url.Values{"password": {"newpass99"}}, current)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/profile/wanda" {
		t.Fatalf("change password: status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	if rec := getWithCookies(env.handler, "/game", current); rec.Code != http.StatusOK {
		t.Errorf("current session after own password change: status %d, want 200", rec.Code)
	}
	if rec := getWithCookies(env.handler, "/game", other); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Errorf("other session after password change: status=%d loc=%q, want redirect to /login", rec.Code, rec.Header().Get("Location"))
	}
}

// Issue #4: removing the player a developer is possessing returns the
// session to the developer instead of logging them out.
func TestRemovePossessedPlayerUnpossesses(t *testing.T) {
	env := sessionTestEnv(t)
	devID, devCookie := registerAndLogin(t, env, "Wanda", "wanda@example.com", true)
	registerAndLogin(t, env, "Xena", "xena@example.com", false)

	rec := postForm(env.handler, "/game/dev/possess", url.Values{"target_name": {"Xena"}}, devCookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/game" {
		t.Fatalf("possess: status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	rec = postForm(env.handler, "/game/dev/remove-player/xena", url.Values{}, devCookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/rankings/younguns" {
		t.Fatalf("remove-player: status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	var sess *store.Session
	if err := env.store.View(t.Context(), func(tx *store.Tx) error {
		var err error
		sess, err = tx.SessionByTokenHash(hashSessionToken(devCookie.Value), env.now)
		return err
	}); err != nil {
		t.Fatalf("session after remove-player: %v (want it returned to Wanda, not deleted)", err)
	}
	if sess.CharacterID != devID || sess.PossessorID != 0 || !sess.Developer {
		t.Errorf("session after remove-player = {char %d, possessor %d, dev %v}, want {char %d, possessor 0, dev true}",
			sess.CharacterID, sess.PossessorID, sess.Developer, devID)
	}
	if rec := getWithCookies(env.handler, "/game/dev", devCookie); rec.Code != http.StatusOK {
		t.Errorf("GET /game/dev after remove-player: status %d, want 200", rec.Code)
	}
}

// A developer who removes their own character while possessing someone is
// logged out, rather than left logged in as the possessed player.
func TestRemovePossessorLogsOut(t *testing.T) {
	env := sessionTestEnv(t)
	_, devCookie := registerAndLogin(t, env, "Wanda", "wanda@example.com", true)
	registerAndLogin(t, env, "Xena", "xena@example.com", false)

	rec := postForm(env.handler, "/game/dev/possess", url.Values{"target_name": {"Xena"}}, devCookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/game" {
		t.Fatalf("possess: status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	rec = postForm(env.handler, "/game/dev/remove-player/wanda", url.Values{}, devCookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/rankings/younguns" {
		t.Fatalf("remove-player: status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := getWithCookies(env.handler, "/game", devCookie); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Errorf("GET /game after removing possessor: status=%d loc=%q, want redirect to /login", rec.Code, rec.Header().Get("Location"))
	}
}

// Issue #5: an invalid z is refused with a message on /game/dev, not a 500.
func TestDevTeleportToCoordsRejectsInvalidZ(t *testing.T) {
	env := sessionTestEnv(t)
	_, devCookie := registerAndLogin(t, env, "Wanda", "wanda@example.com", true)

	for _, form := range []url.Values{
		{"x": {"5"}, "y": {"5"}, "z": {"7"}},
		{"coords": {"5,5,-1"}},
		{"x": {"5"}, "y": {"5"}, "z": {"1"}},
	} {
		rec := postForm(env.handler, "/game/dev/teleport-to-coords", form, devCookie)
		if loc := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || !strings.HasPrefix(loc, "/game/dev?error=Invalid+Coords") {
			t.Errorf("teleport %v: status=%d loc=%q, want redirect to /game/dev?error=Invalid+Coords...", form, rec.Code, loc)
		}
	}
}
