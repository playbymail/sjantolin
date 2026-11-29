// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

func TestCraftBuildRepairChopQuarryAndSacrifice(t *testing.T) {
	d := loadTestData(t)
	st := openTestStore(t)
	// Pick a Summer date (check Calendar) so we can verify field Spring-only rejection too.
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	rng := NewRand(101)

	var aliceID, sid int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(10, 10, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		if err := tx.UpsertTile(11, 10, 0, "forest_2", "westwood"); err != nil {
			return err
		}
		if err := tx.UpsertTile(12, 10, 0, "cliff_bottom", "westwood"); err != nil {
			return err
		}
		if err := tx.UpsertTile(13, 10, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 10, Y: 10, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		sid, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "oakvale", Name: "Oakvale", X: 10, Y: 10, Region: "westwood", FounderID: aliceID, Now: now,
		})
		if err != nil {
			return err
		}
		if err := tx.SetTileSettlement(10, 10, 0, sid); err != nil {
			return err
		}
		if err := tx.SetTileSettlement(13, 10, 0, sid); err != nil {
			return err
		}
		if err := tx.SetTileBuilding(13, 10, 0, "shrine_hunter", 100, false); err != nil {
			return err
		}
		if err := tx.UpsertTile(13, 10, 1, "_interior_shrine_hunter", "westwood"); err != nil {
			return err
		}
		if err := tx.SetTileBuilding(13, 10, 1, "shrine_hunter", 0, false); err != nil {
			return err
		}
		if err := tx.SetTileSettlement(13, 10, 1, sid); err != nil {
			return err
		}
		// Give Alice items & skills for crafting, building, chopping, quarrying, sacrificing.
		for itemID, qty := range map[string]int{
			"flint":      2,
			"stone":      4,
			"stick":      10,
			"log":        10,
			"axe_stone":  2,
			"pick_bone":  2,
			"ivory_tusk": 2,
			"hoe":        1,
		} {
			if err := tx.AddCharacterItem(aliceID, itemID, qty); err != nil {
				return err
			}
		}
		for _, sk := range []string{"construction", "lumberjack", "quarrying", "agriculture", "settling"} {
			if err := tx.AddSkill(aliceID, sk); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	// 1. Craft axe_hand (requires flint + stone tool).
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		_, err := ExecuteAction(tx, d, now, rng, aliceID, "craft", ActionParams{Recipe: "axe_hand"})
		return err
	})
	if err != nil {
		t.Fatalf("craft axe_hand: %v", err)
	}

	// 2. Build totem redirects to /game/settle without spending AP.
	var totemRes ActionResult
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		totemRes, err = ExecuteAction(tx, d, now, rng, aliceID, "build", ActionParams{Building: "totem"})
		return err
	})
	if err != nil || totemRes.Redirect != "/game/settle" {
		t.Fatalf("build totem: res=%+v err=%v, want redirect /game/settle", totemRes, err)
	}

	// 3. Build campfire on (10,10), damage it, then repair (Add Fuel).
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if _, err := ExecuteAction(tx, d, now, rng, aliceID, "build", ActionParams{Building: "campfire"}); err != nil {
			return err
		}
		if err := tx.UpdateTileHP(10, 10, 0, -5, 24); err != nil {
			return err
		}
		_, err := ExecuteAction(tx, d, now, rng, aliceID, "repair", ActionParams{})
		return err
	})
	if err != nil {
		t.Fatalf("build + repair campfire: %v", err)
	}

	// 4. Move to forest_2 (11,10) and chop a tree (costs 4 AP with lumberjack).
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpdateCharacterPos(aliceID, 11, 10, 0); err != nil {
			return err
		}
		_, err := ExecuteAction(tx, d, now, rng, aliceID, "chop", ActionParams{})
		return err
	})
	if err != nil {
		t.Fatalf("chop: %v", err)
	}

	// 5. Move to rockyflat (12,10) and quarry until boulder obtained.
	gotBoulder := false
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpdateCharacterPos(aliceID, 12, 10, 0); err != nil {
			return err
		}
		// Replenish AP for quarry attempts.
		return tx.ChangeAP(aliceID, 100000, 0, 100000, nil)
	})
	if err != nil {
		t.Fatalf("prep quarry: %v", err)
	}
	for range 10 {
		err = st.Update(t.Context(), func(tx *store.Tx) error {
			inv, _, _ := loadItemMap(tx, aliceID)
			if inv["pick_bone"] == 0 {
				_ = tx.AddCharacterItem(aliceID, "pick_bone", 1)
			}
			_, err := ExecuteAction(tx, d, now, rng, aliceID, "quarry", ActionParams{})
			if err != nil {
				return err
			}
			inv, _, _ = loadItemMap(tx, aliceID)
			if inv["boulder"] > 0 {
				gotBoulder = true
			}
			return nil
		})
		if err != nil {
			t.Fatalf("quarry: %v", err)
		}
		if gotBoulder {
			break
		}
	}
	if !gotBoulder {
		t.Fatalf("expected quarry to yield a boulder")
	}

	// 6. Move inside shrine_hunter (13,10,1) and sacrifice ivory_tusk -> increases settlement favor.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpdateCharacterPos(aliceID, 13, 10, 1); err != nil {
			return err
		}
		_, err := ExecuteAction(tx, d, now, rng, aliceID, "sacrifice", ActionParams{Item: "ivory_tusk"})
		return err
	})
	if err != nil {
		t.Fatalf("sacrifice: %v", err)
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		s, err := tx.SettlementByID(sid)
		if err != nil {
			return err
		}
		if s.Favor <= 0 {
			t.Fatalf("expected positive favor after sacrifice, got %d", s.Favor)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify favor: %v", err)
	}
}
