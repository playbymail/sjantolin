// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

func TestMoveAndActionHandlersAndCooldowns(t *testing.T) {
	env := newWebsiteTestEnv(t)

	var aliceID int
	err := env.store.Update(t.Context(), func(tx *store.Tx) error {
		for y := 9; y <= 11; y++ {
			for x := 9; x <= 11; x++ {
				if err := tx.UpsertTile(x, y, 0, "grassland_1", "westwood"); err != nil {
					return err
				}
			}
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 10, Y: 10, Z: 0, Now: env.now,
		})
		return err
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	cookie := loginTestCookie(t, env, aliceID, false)

	// Unauthenticated POST /game/move/e redirects to /login.
	res := postForm(env.handler, "/game/move/e", nil)
	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/login" {
		t.Fatalf("unauth move: status=%d loc=%q", res.Code, res.Header().Get("Location"))
	}

	// Authenticated move east succeeds -> /game.
	res = postForm(env.handler, "/game/move/e", nil, cookie)
	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/game" {
		t.Fatalf("move e: status=%d loc=%q", res.Code, res.Header().Get("Location"))
	}

	// Immediate second move hits 1000ms move cooldown.
	res = postForm(env.handler, "/game/move/w", nil, cookie)
	if res.Code != http.StatusSeeOther || !strings.Contains(res.Header().Get("Location"), "error=") {
		t.Fatalf("move cooldown: status=%d loc=%q", res.Code, res.Header().Get("Location"))
	}

	// Advance clock by 2s and move with redirect=map -> /game/map.
	env.now = env.now.Add(2 * time.Second)
	res = postForm(env.handler, "/game/move/w", url.Values{"redirect": {"map"}}, cookie)
	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/game/map" {
		t.Fatalf("move w redirect=map: status=%d loc=%q", res.Code, res.Header().Get("Location"))
	}

	// Search action succeeds, then immediate second action hits 1500ms cooldown.
	res = postForm(env.handler, "/game/actions/search", nil, cookie)
	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/game" {
		t.Fatalf("search action: status=%d loc=%q", res.Code, res.Header().Get("Location"))
	}
	res = postForm(env.handler, "/game/actions/search", nil, cookie)
	if res.Code != http.StatusSeeOther || !strings.Contains(res.Header().Get("Location"), "wait+before+taking+another+action") {
		t.Fatalf("action cooldown: status=%d loc=%q", res.Code, res.Header().Get("Location"))
	}
}

func TestChatHandlersGetAndPost(t *testing.T) {
	env := newWebsiteTestEnv(t)

	var aliceID int
	err := env.store.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(10, 10, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 10, Y: 10, Z: 0, Now: env.now,
		})
		return err
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	cookie := loginTestCookie(t, env, aliceID, false)

	// POST /game/chat from history redirects back to /game/chat.
	res := postForm(env.handler, "/game/chat", url.Values{
		"origin": {"history"},
		"text":   {"Hello Shintolin"},
	}, cookie)
	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/game/chat" {
		t.Fatalf("post chat history: status=%d loc=%q", res.Code, res.Header().Get("Location"))
	}

	// GET /game/chat renders the posted message.
	res = getWithCookies(env.handler, "/game/chat", cookie)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Hello Shintolin") {
		t.Fatalf("get /game/chat: status=%d body missing message", res.Code)
	}

	// Invalid whisper from history redirects to /game/chat?error=...
	res = postForm(env.handler, "/game/chat", url.Values{
		"origin": {"history"},
		"text":   {"/w @Ghost boo"},
	}, cookie)
	if res.Code != http.StatusSeeOther || !strings.HasPrefix(res.Header().Get("Location"), "/game/chat?error=") {
		t.Fatalf("bad whisper from history: status=%d loc=%q", res.Code, res.Header().Get("Location"))
	}
}

func TestSettleHandlersGetAndPost(t *testing.T) {
	env := newWebsiteTestEnv(t)

	var aliceID int
	err := env.store.Update(t.Context(), func(tx *store.Tx) error {
		for y := 18; y <= 22; y++ {
			for x := 18; x <= 22; x++ {
				if err := tx.UpsertTile(x, y, 0, "grassland_1", "westwood"); err != nil {
					return err
				}
			}
		}
		for _, hc := range [][2]int{{19, 20}, {21, 20}, {20, 19}} {
			if err := tx.SetTileBuilding(hc[0], hc[1], 0, "hut", 35, false); err != nil {
				return err
			}
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 20, Y: 20, Z: 0, Now: env.now,
		})
		if err != nil {
			return err
		}
		if err := tx.AddSkill(aliceID, "settling"); err != nil {
			return err
		}
		return tx.AddCharacterItem(aliceID, "log", 1)
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	cookie := loginTestCookie(t, env, aliceID, false)

	res := getWithCookies(env.handler, "/game/settle", cookie)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Settle!") {
		t.Fatalf("GET /game/settle: status=%d missing form", res.Code)
	}

	res = postForm(env.handler, "/game/settle", url.Values{"name": {"Riverbend"}}, cookie)
	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/game" {
		t.Fatalf("POST /game/settle: status=%d loc=%q", res.Code, res.Header().Get("Location"))
	}
}

func TestSkillsHandlersGetBuySell(t *testing.T) {
	env := newWebsiteTestEnv(t)

	var aliceID int
	err := env.store.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 3, Y: 4, Z: 0, Now: env.now,
		})
		if err != nil {
			return err
		}
		return tx.GiveXP(aliceID, "wanderer", 60)
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	cookie := loginTestCookie(t, env, aliceID, false)

	res := getWithCookies(env.handler, "/game/skills", cookie)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "0 of 17 Skills Learned") {
		t.Fatalf("GET /game/skills: status=%d", res.Code)
	}

	rootID := env.data.SkillTrees["wanderer"].Skills[0].ID
	res = postForm(env.handler, "/game/skills/buy/"+rootID, nil, cookie)
	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/game/skills" {
		t.Fatalf("POST buy skill: status=%d loc=%q", res.Code, res.Header().Get("Location"))
	}

	res = getWithCookies(env.handler, "/game/skills", cookie)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "1 of 17 Skills Learned") {
		t.Fatalf("GET /game/skills after buy: status=%d", res.Code)
	}

	res = postForm(env.handler, "/game/skills/sell/"+rootID, nil, cookie)
	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/game/skills" {
		t.Fatalf("POST sell skill: status=%d loc=%q", res.Code, res.Header().Get("Location"))
	}
}
