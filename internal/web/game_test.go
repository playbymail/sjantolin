// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

func loginTestCookie(t *testing.T, env *testEnv, charID int, dev bool) *http.Cookie {
	t.Helper()
	raw, hash, err := generateSessionToken()
	if err != nil {
		t.Fatalf("generateSessionToken: %v", err)
	}
	err = env.store.Update(t.Context(), func(tx *store.Tx) error {
		return tx.CreateSession(store.Session{
			TokenHash:   hash,
			CharacterID: charID,
			Developer:   dev,
			Created:     env.now,
			Expires:     env.now.Add(24 * time.Hour),
		})
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	return &http.Cookie{Name: sessionCookieName, Value: raw}
}

func TestGameViewExteriorInteriorDazedAndBanned(t *testing.T) {
	env := newWebsiteTestEnv(t)

	var aliceID, bobID, dazedID, bannedID, settlementID int
	err := env.store.Update(t.Context(), func(tx *store.Tx) error {
		// 3x3 patch around (10,10) with a hut on (10,10).
		for y := 9; y <= 11; y++ {
			for x := 9; x <= 11; x++ {
				if err := tx.UpsertTile(x, y, 0, "grassland_1", "westwood"); err != nil {
					return err
				}
			}
		}
		if err := tx.UpsertTile(11, 10, 0, "forest_3", "westwood"); err != nil {
			return err
		}
		if err := tx.SetTileBuilding(10, 10, 0, "hut", 35, false); err != nil {
			return err
		}
		if err := tx.SetTileWriting(10, 10, 0, "BEWARE <script>alert(1)</script>"); err != nil {
			return err
		}
		if err := tx.UpsertTile(10, 10, 1, "_interior_hut", "westwood"); err != nil {
			return err
		}
		if err := tx.SetTileBuilding(10, 10, 1, "hut", 0, false); err != nil {
			return err
		}
		if err := tx.SetTileWriting(10, 10, 1, "HOME SWEET HUT"); err != nil {
			return err
		}

		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 10, Y: 10, Z: 0, Now: env.now,
		})
		if err != nil {
			return err
		}
		settlementID, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "oakvale", Name: "Oakvale", X: 10, Y: 10, Region: "westwood", FounderID: aliceID, Now: env.now,
		})
		if err != nil {
			return err
		}
		if err := tx.SetTileSettlement(10, 10, 0, settlementID); err != nil {
			return err
		}
		if err := tx.SetTileSettlement(10, 10, 1, settlementID); err != nil {
			return err
		}
		if err := tx.AddCharacterItem(aliceID, "ocarina", 1); err != nil {
			return err
		}
		if err := tx.AddCharacterItem(aliceID, "stick", 4); err != nil {
			return err
		}
		if err := tx.AddCharacterItem(aliceID, "axe_stone", 1); err != nil {
			return err
		}
		if err := tx.AddCharacterItem(aliceID, "flint", 1); err != nil {
			return err
		}
		if err := tx.AddSkill(aliceID, "foraging"); err != nil {
			return err
		}
		if err := tx.AddSkill(aliceID, "triage"); err != nil {
			return err
		}
		if err := tx.GiveXP(aliceID, "wanderer", 1234); err != nil {
			return err
		}
		if err := tx.SetCharacterDeveloper(aliceID, true); err != nil {
			return err
		}

		// Ally standing outside with Alice.
		bobID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "bob", Name: "Bob", Email: "bob@example.com", X: 10, Y: 10, Z: 0, Now: env.now,
		})
		if err != nil {
			return err
		}
		if err := tx.JoinSettlement(settlementID, bobID, false, env.now); err != nil {
			return err
		}
		if err := tx.SetCharacterHP(bobID, 30, nil); err != nil {
			return err
		}

		// Dazed player inside the hut (also used to test dazed view and kick_out).
		dazedID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "sleepy", Name: "Sleepy", Email: "sleepy@example.com", X: 10, Y: 10, Z: 1, Now: env.now,
		})
		if err != nil {
			return err
		}
		deathTime := env.now.Add(-4 * time.Hour)
		if err := tx.SetCharacterHP(dazedID, 0, &deathTime); err != nil {
			return err
		}

		// Banned player.
		bannedID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "griefer", Name: "Griefer", Email: "griefer@example.com", X: 10, Y: 10, Z: 0, Now: env.now,
		})
		if err != nil {
			return err
		}
		if err := tx.SetCharacterBanned(bannedID, true); err != nil {
			return err
		}

		// Boar on Alice's tile (injured so triage shows HP).
		boarID, err := tx.CreateCreature(store.NewCreature{
			CreatureType: "boar", Name: "Boar", X: 10, Y: 10, Z: 0, HP: 15, Now: env.now,
		})
		if err != nil {
			return err
		}
		if err := tx.SetCharacterHP(boarID, 9, nil); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	aliceCookie := loginTestCookie(t, env, aliceID, true)

	// 1. Exterior /game view (with ?error= query string).
	rec := getWithCookies(env.handler, "/game?error=Bad+move+%3Cscript%3E", aliceCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /game exterior = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	wantExterior := []string{
		"Alice from Oakvale",
		`/settlements/oakvale`,
		"Westwood",
		"Developer Tools",
		`action="/logout"`,
		`action="/game/move/enter"`,
		`action="/game/move/e"`,
		`action="/game/actions/dig"`,
		`action="/game/actions/search"`,
		`action="/game/actions/repair"`,
		`action="/game/actions/attack_building"`,
		`action="/game/actions/attack_player"`,
		`action="/game/actions/use_player"`,
		`action="/game/actions/give_player"`,
		`action="/game/actions/use_self"`,
		`action="/game/actions/craft"`,
		`action="/game/actions/drop"`,
		`action="/game/chat"`,
		"35/50",
		"1,234",
		"Level 3",
		`class="ally" href="/profile/bob"`,
		"(30/50)",
		"wild boar (9/15)",
		"BEWARE &lt;script&gt;alert(1)&lt;/script&gt;",
		"Bad move &lt;script&gt;",
		"&#43;3 AP/hour",
	}
	for _, want := range wantExterior {
		if !strings.Contains(body, want) {
			t.Errorf("exterior /game missing %q", want)
		}
	}
	if strings.Contains(body, "getdrip.com") || strings.Contains(body, "<script>alert(1)</script>") {
		t.Errorf("exterior /game contained forbidden script tag")
	}

	// 2. Interior /game view (move Alice into z=1 hut with Sleepy).
	if err := env.store.Update(t.Context(), func(tx *store.Tx) error {
		return tx.UpdateCharacterPos(aliceID, 10, 10, 1)
	}); err != nil {
		t.Fatalf("move inside: %v", err)
	}
	rec = getWithCookies(env.handler, "/game/", aliceCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /game/ interior = %d, want 200", rec.Code)
	}
	body = rec.Body.String()
	wantInterior := []string{
		`action="/game/move/exit"`,
		"tile-nothing",
		"Maximum Occupancy: 2",
		"35/50",
		"&#43;3.5 AP/hour",
		`action="/game/actions/kick_out"`,
		"Kick to Outside",
		"HOME SWEET HUT",
		"walls of the hut",
		`class="label label-danger">dazed`,
	}
	for _, want := range wantInterior {
		if !strings.Contains(body, want) {
			t.Errorf("interior /game/ missing %q", want)
		}
	}

	// 3. Dazed player view (TooSoon -> FlipClock countdown, actions hidden).
	dazedCookie := loginTestCookie(t, env, dazedID, false)
	rec = getWithCookies(env.handler, "/game", dazedCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /game dazed = %d, want 200", rec.Code)
	}
	body = rec.Body.String()
	for _, want := range []string{"YOU ARE DAZED", "dazed-countdown", "in 20 hours", "Dazed"} {
		if !strings.Contains(body, want) {
			t.Errorf("dazed /game missing %q", want)
		}
	}
	if strings.Contains(body, `id="actions-location"`) {
		t.Errorf("dazed /game should hide action tabs")
	}

	// Mark Sleepy as revivable -> Recover button for 0 AP appears.
	if err := env.store.Update(t.Context(), func(tx *store.Tx) error {
		return tx.SetCharacterRevivable(dazedID, 20)
	}); err != nil {
		t.Fatalf("SetCharacterRevivable: %v", err)
	}
	rec = getWithCookies(env.handler, "/game", dazedCookie)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Recover from your daze with 20 HP") {
		t.Errorf("revivable dazed /game missing recover button")
	}

	// 4. Banned player view.
	bannedCookie := loginTestCookie(t, env, bannedID, false)
	rec = getWithCookies(env.handler, "/game", bannedCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /game banned = %d, want 200", rec.Code)
	}
	body = rec.Body.String()
	if !strings.Contains(body, "THIS ACCOUNT<br>IS BANNED") || !strings.Contains(body, "griefer@example.com") {
		t.Errorf("banned /game missing expected notice")
	}
}

func TestAll75ChatMessageTemplatesRender(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	ts, err := loadTemplates()
	if err != nil {
		t.Fatalf("loadTemplates: %v", err)
	}
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	sent := now.Add(-5 * time.Minute)
	odds := 0.25

	type msgCase struct {
		name    string
		msgType string
		volume  string
		text    string
		sender  int
		payload game.MessagePayload
		want    string
	}

	cases := []msgCase{
		{"announcement", "announcement", "", "Hello **world** <script>bad()</script>", 0, game.MessagePayload{}, "<strong>world</strong>"},
		{"attack", "attack", "", "", 1, game.MessagePayload{Weapon: "axe_stone", Damage: 4, Kill: true, Frags: 1, TargetName: "Bob", TargetSlug: "bob", Loot: map[string]int{"meat": 2}}, "You slashed"},
		{"attack_nearby", "attack_nearby", "", "", 2, game.MessagePayload{Weapon: "spear_stone", Damage: 3, TargetCreature: "boar", Response: "flee"}, "stabbed"},
		{"attacked", "attacked", "", "", 2, game.MessagePayload{Weapon: "staff", Damage: 2, Kill: true, KickedFromSettlement: true, SettlementSlug: "oak", SettlementName: "Oak"}, "cudgeled"},
		{"autoeat", "autoeat", "", "", 1, game.MessagePayload{Food: "bread"}, "Feeling hungry, you ate the flatbread"},
		{"built", "built", "", "", 1, game.MessagePayload{Building: "hut", Broken: game.BrokenField{Items: []string{"stone_carpentry"}}}, "You built a Hut"},
		{"built_nearby", "built_nearby", "", "", 2, game.MessagePayload{Building: "hut"}, "built a Hut"},
		{"campfire_low", "campfire_low", "", "", 0, game.MessagePayload{}, "begins to wane"},
		{"campfire_destroyed", "campfire_destroyed", "", "", 0, game.MessagePayload{}, "burned away to nothing"},
		{"changed_vote", "changed_vote", "", "", 1, game.MessagePayload{VotingForID: 2, VotingForSlug: "bob", VotingForName: "Bob"}, "casting your vote for"},
		{"chop", "chop", "", "", 1, game.MessagePayload{Tool: "axe_stone", Broken: game.BrokenField{Flag: true}}, "chop down a tree"},
		{"craft", "craft", "", "", 1, game.MessagePayload{Gives: &game.MessageGives{Items: map[string]int{"staff": 1}}, Broken: game.BrokenField{Items: []string{"knife_flint"}}}, "You craft a staff"},
		{"damage_building", "damage_building", "", "", 1, game.MessagePayload{Hit: true, Weapon: "axe_stone", Building: "hut", Damage: 3, Destroyed: true}, "destroying it"},
		{"damage_building_nearby", "damage_building_nearby", "", "", 2, game.MessagePayload{Hit: false, Weapon: "axe_stone", Building: "hut"}, "missed"},
		{"damage_building_inside", "damage_building_inside", "", "", 2, game.MessagePayload{Hit: true, Weapon: "axe_stone", Building: "hut", Damage: 3}, "outside slashing"},
		{"damage_settlement_building", "damage_settlement_building", "", "", 2, game.MessagePayload{Hit: true, Weapon: "axe_stone", Building: "hut", Damage: 3, SettlementSlug: "oak", SettlementName: "Oak"}, "Guards report someone"},
		{"destroyed_inside", "destroyed_inside", "", "", 0, game.MessagePayload{Building: "hut", DestroyerSlug: "bob", DestroyerName: "Bob"}, "rush out into the open air"},
		{"destroyed_nearby", "destroyed_nearby", "", "", 0, game.MessagePayload{Building: "hut", DestroyerSlug: "bob", DestroyerName: "Bob"}, "nearby Hut was destroyed"},
		{"destroyed_settlement_building", "destroyed_settlement_building", "", "", 0, game.MessagePayload{Building: "hut", SettlementSlug: "oak", SettlementName: "Oak", DestroyerSlug: "bob", DestroyerName: "Bob"}, "Guards report that the Hut"},
		{"dig", "dig", "", "", 1, game.MessagePayload{Found: "clay", Broken: game.BrokenField{Flag: true}, BrokenItem: "spade"}, "Digging a hole, you find a <strong>lump of clay</strong>"},
		{"drop", "drop", "", "", 1, game.MessagePayload{Item: "stick", Quantity: 2}, "You drop 2x stick"},
		{"drowning", "drowning", "", "", 0, game.MessagePayload{Damage: 5, Kill: true}, "you drown"},
		{"election", "election", "", "", 0, game.MessagePayload{WinnerSlug: "alice", WinnerName: "Alice", LoserSlug: "bob", LoserName: "Bob", LeaderTitle: "Chief", SettlementSlug: "oak", SettlementName: "Oak"}, "become Chief of"},
		{"election_vacant", "election", "", "", 0, game.MessagePayload{WinnerSlug: "alice", WinnerName: "Alice", LeaderTitle: "Chief", SettlementSlug: "oak", SettlementName: "Oak"}, "has been elected to become Chief of"},
		{"evicted", "evicted", "", "", 2, game.MessagePayload{SettlementSlug: "oak", SettlementName: "Oak"}, "You have been kicked out of"},
		{"evicted_settlement", "evicted_settlement", "", "", 2, game.MessagePayload{TargetSlug: "carl", TargetName: "Carl", SettlementSlug: "oak", SettlementName: "Oak"}, "has been kicked out of"},
		{"fed", "fed", "", "", 2, game.MessagePayload{Item: "bread"}, "fed <b>you</b> flatbread"},
		{"feed", "feed", "", "", 1, game.MessagePayload{Item: "bread", TargetSlug: "bob", TargetName: "Bob"}, "You fed the flatbread"},
		{"fill", "fill", "", "", 1, game.MessagePayload{}, "filled a pot with water"},
		{"give", "give", "", "", 1, game.MessagePayload{Item: "stick", Quantity: 3, Building: "stockpile"}, "You gave 3x stick to the Stockpile"},
		{"given", "given", "", "", 2, game.MessagePayload{Item: "stick", Quantity: 3}, "gave you 3x stick"},
		{"give_nearby", "give_nearby", "", "", 2, game.MessagePayload{Item: "stick", Quantity: 3, TargetSlug: "carl", TargetName: "Carl"}, "gave 3x stick to"},
		{"harvest", "harvest", "", "", 1, game.MessagePayload{Amount: 10, Remaining: 0}, "harvest 10 wheat"},
		{"heal", "heal", "", "", 1, game.MessagePayload{Item: "poultice", TargetSlug: "bob", TargetName: "Bob", Amount: 10, Remaining: 5}, "healing <span class=\"heal\">10 HP</span>"},
		{"healed", "healed", "", "", 2, game.MessagePayload{Item: "poultice", Amount: 10, Remaining: 0}, "No HP remains unhealed"},
		{"heal_nearby", "heal_nearby", "", "", 2, game.MessagePayload{Item: "poultice", TargetSlug: "carl", TargetName: "Carl", Amount: 10, Remaining: 4}, "4 HP remains unhealed"},
		{"hungry", "hungry", "", "", 0, game.MessagePayload{HPLost: 2, HPMaxLost: 1}, "lost 2 HP and 1 Max HP"},
		{"join", "join", "", "", 1, game.MessagePayload{SettlementSlug: "oak", SettlementName: "Oak"}, "You pledge allegiance to"},
		{"join_nearby", "join_nearby", "", "", 2, game.MessagePayload{SettlementSlug: "oak", SettlementName: "Oak"}, "has pledged allegiance"},
		{"kicked_from_settlement", "kicked_from_settlement", "", "", 2, game.MessagePayload{TargetSlug: "carl", TargetName: "Carl", SettlementSlug: "oak", SettlementName: "Oak"}, "out of the settlement of"},
		{"kicked", "kicked", "", "", 2, game.MessagePayload{Building: "hut"}, "kicked you out of the Hut"},
		{"kick_out", "kick_out", "", "", 1, game.MessagePayload{TargetSlug: "bob", TargetName: "Bob", Building: "hut"}, "You kick"},
		{"kick_out_nearby", "kick_out_nearby", "", "", 2, game.MessagePayload{TargetSlug: "carl", TargetName: "Carl", Building: "hut"}, "out of the Hut"},
		{"kicked_out", "kicked_out", "", "", 2, game.MessagePayload{TargetSlug: "carl", TargetName: "Carl", SettlementSlug: "oak", SettlementName: "Oak"}, "no longer a provisional resident"},
		{"learned", "learned", "", "", 1, game.MessagePayload{SkillName: "Foraging"}, "learned the arts of Foraging"},
		{"left", "left", "", "", 1, game.MessagePayload{SettlementSlug: "oak", SettlementName: "Oak"}, "You are no longer a resident"},
		{"left_nearby", "left_nearby", "", "", 2, game.MessagePayload{SettlementSlug: "oak", SettlementName: "Oak"}, "is no longer a resident"},
		{"nonprovisional", "nonprovisional", "", "", 2, game.MessagePayload{SettlementSlug: "oak", SettlementName: "Oak"}, "full-fledged resident"},
		{"ocarina", "ocarina", "", "", 1, game.MessagePayload{TargetID: 2, TargetSlug: "bob", TargetName: "Bob"}, "on your ocarina"},
		{"ocarina_nearby", "ocarina_nearby", "", "", 2, game.MessagePayload{TargetID: 3, TargetSlug: "carl", TargetName: "Carl"}, "on their ocarina"},
		{"quarry", "quarry", "", "", 1, game.MessagePayload{Success: true, Tool: "pick_stone"}, "work free a large boulder"},
		{"repair", "repair", "", "", 1, game.MessagePayload{Building: "campfire", Gives: &game.MessageGives{TileHP: 5}}, "throw a stick on the fire"},
		{"repair_nearby", "repair_nearby", "", "", 2, game.MessagePayload{Building: "hut", Gives: &game.MessageGives{TileHP: 15}}, "repaired the Hut for"},
		{"revive", "revive", "", "", 1, game.MessagePayload{Item: "tea", TargetSlug: "bob", TargetName: "Bob"}, "Their daze begins to subside"},
		{"revived", "revived", "", "", 2, game.MessagePayload{Item: "tea", Amount: 20}, "You feel your daze begin to subside"},
		{"revive_nearby", "revive_nearby", "", "", 2, game.MessagePayload{TargetID: 2, Amount: 10}, "revives themself"},
		{"sacrifice", "sacrifice", "", "", 2, game.MessagePayload{Item: "ivory_tusk", Count: 1, Favor: 1, SettlementSlug: "oak", SettlementName: "Oak"}, "gained 1 favor"},
		{"search", "search", "", "", 1, game.MessagePayload{Item: "stick", Count: 1, TotalOdds: &odds}, "moderate resources"},
		{"settled", "settled", "", "", 1, game.MessagePayload{Slug: "oak", Name: "Oak"}, "May it grow and prosper"},
		{"settled_nearby", "settled_nearby", "", "", 2, game.MessagePayload{Slug: "oak", Name: "Oak"}, "established the settlement"},
		{"settlement_removed", "settlement_removed", "", "", 0, game.MessagePayload{SettlementSlug: "oak", SettlementName: "Oak", DestroyerSlug: "bob", DestroyerName: "Bob"}, "wiped off the map"},
		{"social-say", "social", "say", "Hello <world>", 1, game.MessagePayload{}, `You say, "Hello &lt;world&gt;".`},
		{"social-emote", "social", "emote", "waves", 2, game.MessagePayload{}, "You see"},
		{"social-ooc", "social", "ooc", "brb", 2, game.MessagePayload{}, "OOC"},
		{"social-settlement", "social", "settlement", "rally", 2, game.MessagePayload{}, "Settlement"},
		{"social-shout", "social", "shout", "HEY", 1, game.MessagePayload{}, `You shout, "HEY".`},
		{"social-whisper", "social", "whisper", "psst", 2, game.MessagePayload{TargetID: 1, TargetSlug: "alice", TargetName: "Alice"}, "to you."},
		{"social-unknown", "social", "telepathy", "hmm", 2, game.MessagePayload{}, "social-unknown"},
		{"sow", "sow", "", "", 1, game.MessagePayload{}, "You sow the field"},
		{"storm_damage_building_exterior", "storm_damage_building_exterior", "", "", 0, game.MessagePayload{Building: "hut", Damage: 10, Destroyed: true}, "The Hut was destroyed"},
		{"storm_damage_building_interior", "storm_damage_building_interior", "", "", 0, game.MessagePayload{Building: "hut", Damage: 10, Destroyed: true}, "rush out into the open air"},
		{"take", "take", "", "", 1, game.MessagePayload{Item: "stick", Quantity: 2, Building: "stockpile"}, "You took 2x stick"},
		{"take_nearby", "take_nearby", "", "", 2, game.MessagePayload{Item: "stick", Quantity: 2, Building: "stockpile"}, "took 2x stick"},
		{"unlearned", "unlearned", "", "", 1, game.MessagePayload{SkillName: "Foraging"}, "unlearned the arts of Foraging"},
		{"water", "water", "", "", 1, game.MessagePayload{}, "You water the field"},
		{"write", "write", "", "", 1, game.MessagePayload{Outside: true, Building: "signpost", Message: "North ->"}, "on the Signpost"},
		{"write_nearby", "write_nearby", "", "", 2, game.MessagePayload{Outside: false, Building: "hut", Message: "Hi"}, "on the walls"},
		{"unknown-type", "mystery_event", "", "", 2, game.MessagePayload{}, "??? (mystery_event) ???"},
	}

	tpl := ts.game["game.html"]
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rawPayload, err := json.Marshal(tc.payload)
			if err != nil {
				t.Fatalf("marshal payload: %v", err)
			}
			decoded, err := game.DecodeMessagePayload(string(rawPayload))
			if err != nil {
				t.Fatalf("DecodeMessagePayload: %v", err)
			}
			gm := game.GameMessage{
				Raw: store.ChatMessage{
					ID:         i + 1,
					Type:       tc.msgType,
					Volume:     tc.volume,
					SenderID:   tc.sender,
					SenderName: "Sender",
					SenderSlug: "sender",
					Text:       tc.text,
					Sent:       sent,
				},
				Payload: decoded,
			}
			mv := buildChatMessageView(d, gm, 1, true, now)

			var buf bytes.Buffer
			err = tpl.ExecuteTemplate(&buf, "chat_list", struct {
				Messages   []chatMessageView
				ChatOrigin string
			}{
				Messages: []chatMessageView{mv},
			})
			if err != nil {
				t.Fatalf("ExecuteTemplate(%s): %v", tc.name, err)
			}
			out := buf.String()
			if !strings.Contains(out, tc.want) {
				t.Errorf("template %s output missing %q:\n%s", tc.name, tc.want, out)
			}
			if !strings.Contains(out, "5 minutes ago") {
				t.Errorf("template %s missing relative timestamp:\n%s", tc.name, out)
			}
			if strings.Contains(out, "<script>") {
				t.Errorf("template %s leaked raw script tag:\n%s", tc.name, out)
			}
		})
	}
}

func TestFormattingHelpers(t *testing.T) {
	if got := formatWithCommas(1234567); got != "1,234,567" {
		t.Errorf("formatWithCommas(1234567) = %q", got)
	}
	if got := formatWithCommas(42); got != "42" {
		t.Errorf("formatWithCommas(42) = %q", got)
	}
	if got := formatRounded(3.04); got != "3" {
		t.Errorf("formatRounded(3.04) = %q", got)
	}
	if got := formatRounded(3.56); got != "3.6" {
		t.Errorf("formatRounded(3.56) = %q", got)
	}
	if got := describeList([]string{"a", "b", "c"}); got != "a, b, and c" {
		t.Errorf("describeList = %q", got)
	}
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	if got := formatFromNow(now.Add(-20*time.Second), now); got != "a few seconds ago" {
		t.Errorf("formatFromNow(-20s) = %q", got)
	}
	if got := formatFromNow(now.Add(2*time.Hour), now); got != "in 2 hours" {
		t.Errorf("formatFromNow(+2h) = %q", got)
	}
}

func TestQuantityOptions(t *testing.T) {
	for _, tc := range []struct {
		n    int
		want []int // tail of the list beyond the dense prefix; nil means seq1(n)
	}{
		{0, nil}, {1, nil}, {7, nil}, {100, nil},
		{101, []int{101}},
		{150, []int{150}},
		{200, []int{200}},
		{201, []int{200, 201}},
		{1000, []int{200, 500, 1000}},
		{1234, []int{200, 500, 1000, 1234}},
	} {
		got := quantityOptions(tc.n)
		want := seq1(tc.n)
		if tc.want != nil {
			want = append(seq1(quantityOptionsDense), tc.want...)
		}
		if !slicesEqual(got, want) {
			t.Errorf("quantityOptions(%d) = %v, want %v", tc.n, got, want)
		}
	}
	for _, n := range []int{1 << 31, math.MaxInt} {
		got := quantityOptions(n)
		if len(got) > 160 {
			t.Errorf("quantityOptions(%d) has %d entries, want at most 160", n, len(got))
		}
		if got[len(got)-1] != n {
			t.Errorf("quantityOptions(%d) last = %d, want %d", n, got[len(got)-1], n)
		}
		for i := 1; i < len(got); i++ {
			if got[i] <= got[i-1] {
				t.Fatalf("quantityOptions(%d) not increasing at %d: %v", n, i, got[i-1:i+1])
			}
		}
	}
}

func slicesEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestGameViewHugeStackIsBounded covers issue #6: GET /game with a stack of
// 2^31-1 items renders a bounded quantity dropdown.
func TestGameViewHugeStackIsBounded(t *testing.T) {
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
		if err != nil {
			return err
		}
		return tx.AddCharacterItem(aliceID, "log", math.MaxInt32)
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	rec := getWithCookies(env.handler, "/game", loginTestCookie(t, env, aliceID, false))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /game = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `<option value="2147483647">2147483647x</option>`) {
		t.Error("drop dropdown is missing the full-stack option")
	}
	if n := strings.Count(body, "x</option>"); n > 200 {
		t.Errorf("GET /game rendered %d quantity options, want at most 200", n)
	}
}
