// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/game"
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
	env.now = env.now.Add(3 * time.Second) // past the chat cooldown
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

// TestRefusedRequestsDoNotUseCooldowns covers issue #3: requests refused for an
// unknown direction, an unavailable action, daze, or lack of AP must not record
// the move, action, or attack_building cooldowns.
func TestRefusedRequestsDoNotUseCooldowns(t *testing.T) {
	env := newWebsiteTestEnv(t)

	var aliceID int
	err := env.store.Update(t.Context(), func(tx *store.Tx) error {
		for y := 9; y <= 11; y++ {
			for x := 9; x <= 12; x++ {
				if err := tx.UpsertTile(x, y, 0, "grassland_1", "westwood"); err != nil {
					return err
				}
			}
		}
		if err := tx.SetTileBuilding(12, 10, 0, "hut", 35, false); err != nil {
			return err
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 10, Y: 10, Z: 0, Now: env.now,
		})
		if err != nil {
			return err
		}
		return tx.AddCharacterItem(aliceID, "axe_stone", 1)
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	cookie := loginTestCookie(t, env, aliceID, false)

	expect := func(step, path string, form url.Values, want string) {
		t.Helper()
		res := postForm(env.handler, path, form, cookie)
		loc := res.Header().Get("Location")
		if res.Code != http.StatusSeeOther {
			t.Fatalf("%s: status=%d loc=%q", step, res.Code, loc)
		}
		if want == "" {
			if loc != "/game" {
				t.Fatalf("%s: want success, loc=%q", step, loc)
			}
		} else if !strings.Contains(loc, want) {
			t.Fatalf("%s: want %q in loc=%q", step, want, loc)
		}
	}
	setChar := func(hp, apMilli int) {
		t.Helper()
		if err := env.store.Update(t.Context(), func(tx *store.Tx) error {
			if err := tx.SetCharacterHP(aliceID, hp, nil); err != nil {
				return err
			}
			return tx.SetCharacterAP(aliceID, apMilli)
		}); err != nil {
			t.Fatalf("set hp/ap: %v", err)
		}
	}

	// An unknown direction does not use the move cooldown.
	expect("move north", "/game/move/north", nil, "Invalid+direction")
	expect("move e after bad direction", "/game/move/e", nil, "")

	// An unavailable action (no building here) uses neither cooldown.
	env.now = env.now.Add(2 * time.Second)
	expect("attack_building without building", "/game/actions/attack_building", url.Values{"item": {"axe_stone"}}, "Invalid+Action")
	expect("search after invalid action", "/game/actions/search", nil, "")

	// A dazed character's refused action does not use the action cooldown.
	env.now = env.now.Add(2 * time.Second)
	setChar(0, 100_000)
	expect("search while dazed", "/game/actions/search", nil, "dazed")
	setChar(50, 100_000)
	expect("search after dazed refusal", "/game/actions/search", nil, "")

	// An action refused for lack of AP does not use the action cooldown.
	env.now = env.now.Add(2 * time.Second)
	setChar(50, 0)
	expect("search without AP", "/game/actions/search", nil, "enough+AP")
	setChar(50, 100_000)
	expect("search after AP refusal", "/game/actions/search", nil, "")

	// The earlier refused attack_building did not start the 60 s cooldown;
	// an available attack does, and the next one is refused.
	env.now = env.now.Add(2 * time.Second)
	expect("move e to hut", "/game/move/e", nil, "")
	env.now = env.now.Add(2 * time.Second)
	expect("attack_building", "/game/actions/attack_building", url.Values{"item": {"axe_stone"}}, "")
	env.now = env.now.Add(2 * time.Second)
	expect("attack_building again", "/game/actions/attack_building", url.Values{"item": {"axe_stone"}}, "wait+before+attacking+a+building+again")
	// The refused attack still recorded the action cooldown, as in the original.
	expect("search right after", "/game/actions/search", nil, "wait+before+taking+another+action")
}

// TestChatCooldownAndLimits checks that a character cannot post chat faster
// than the chat cooldown, that over-long lines are refused, and that an
// oversized request body is refused before any form parsing stores anything.
func TestChatCooldownAndLimits(t *testing.T) {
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

	post := func(text string) string {
		t.Helper()
		res := postForm(env.handler, "/game/chat", url.Values{"text": {text}}, cookie)
		if res.Code != http.StatusSeeOther {
			t.Fatalf("post chat: status=%d", res.Code)
		}
		return res.Header().Get("Location")
	}

	if loc := post("msg-alpha"); loc != "/game" {
		t.Fatalf("first chat: loc=%q, want /game", loc)
	}
	if loc := post("msg-bravo"); !strings.Contains(loc, "wait+before+speaking+again") {
		t.Fatalf("chat inside cooldown: loc=%q, want wait error", loc)
	}
	env.now = env.now.Add(2 * time.Second)
	if loc := post("msg-charlie"); loc != "/game" {
		t.Fatalf("chat after cooldown: loc=%q, want /game", loc)
	}

	env.now = env.now.Add(2 * time.Second)
	if loc := post(strings.Repeat("x", game.MaxChatLength+1)); !strings.Contains(loc, "Message+too+long") {
		t.Fatalf("over-long chat: loc=%q, want too-long error", loc)
	}

	env.now = env.now.Add(2 * time.Second)
	if loc := post(strings.Repeat("y", MaxRequestBodyBytes+1)); !strings.Contains(loc, "error=") {
		t.Fatalf("oversized body: loc=%q, want error", loc)
	}

	res := getWithCookies(env.handler, "/game/chat", cookie)
	body := res.Body.String()
	if !strings.Contains(body, "msg-alpha") || strings.Contains(body, "msg-bravo") || !strings.Contains(body, "msg-charlie") ||
		strings.Contains(body, "xxxxxxxxxx") || strings.Contains(body, "yyyyyyyyyy") {
		t.Errorf("chat history should hold only first and third")
	}
}
