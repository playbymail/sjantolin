// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// findSeasonTime returns a deterministic UTC timestamp in the requested in-game season.
func findSeasonTime(want data.Season) time.Time {
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	for i := range 20 {
		t := base.Add(time.Duration(i) * 24 * time.Hour)
		if Calendar(t).Season == want {
			return t
		}
	}
	return base
}

func TestFarmingLifecycleDigFillSowWaterHarvest(t *testing.T) {
	d := loadTestData(t)
	st := openTestStore(t)
	springNow := findSeasonTime(data.Spring)
	autumnNow := findSeasonTime(data.Autumn)
	rng := NewRand(202)

	var aliceID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(1, 1, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		if err := tx.UpsertTile(2, 1, 0, "river_stream", "westwood"); err != nil {
			return err
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 1, Y: 1, Z: 0, Now: springNow,
		})
		if err != nil {
			return err
		}
		for _, sk := range []string{"foraging", "agriculture"} {
			if err := tx.AddSkill(aliceID, sk); err != nil {
				return err
			}
		}
		for itemID, qty := range map[string]int{
			"spade":        2,
			"pot":          1,
			"hoe":          1,
			"wheat":        11, // field_sow requires > 10
			"sickle_stone": 1,
		} {
			if err := tx.AddCharacterItem(aliceID, itemID, qty); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	// 1. Dig on grassland_1 until an onion is found.
	foundOnion := false
	for range 20 {
		err = st.Update(t.Context(), func(tx *store.Tx) error {
			inv, _, _ := loadItemMap(tx, aliceID)
			if inv["spade"] == 0 {
				_ = tx.AddCharacterItem(aliceID, "spade", 1)
			}
			_, err := ExecuteAction(tx, d, springNow, rng, aliceID, "dig", ActionParams{})
			if err != nil {
				return err
			}
			inv, _, _ = loadItemMap(tx, aliceID)
			if inv["onion"] > 0 {
				foundOnion = true
			}
			return nil
		})
		if err != nil {
			t.Fatalf("dig: %v", err)
		}
		if foundOnion {
			break
		}
	}
	if !foundOnion {
		t.Fatalf("expected dig on grassland_1 to find an onion")
	}

	// 2. Fill pot at river_stream (2,1).
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpdateCharacterPos(aliceID, 2, 1, 0); err != nil {
			return err
		}
		_, err := ExecuteAction(tx, d, springNow, rng, aliceID, "fill", ActionParams{})
		return err
	})
	if err != nil {
		t.Fatalf("fill: %v", err)
	}

	// 3. Build field on (1,1) in Spring, sow 10 wheat, water with pot_water.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpdateCharacterPos(aliceID, 1, 1, 0); err != nil {
			return err
		}
		if err := tx.ChangeAP(aliceID, 100000, 0, 100000, nil); err != nil {
			return err
		}
		if _, err := ExecuteAction(tx, d, springNow, rng, aliceID, "build", ActionParams{Building: "field"}); err != nil {
			return err
		}
		if _, err := ExecuteAction(tx, d, springNow, rng, aliceID, "field_sow", ActionParams{Item: "wheat"}); err != nil {
			return err
		}
		_, err := ExecuteAction(tx, d, springNow, rng, aliceID, "field_water", ActionParams{Item: "pot_water"})
		return err
	})
	if err != nil {
		t.Fatalf("build+sow+water field: %v", err)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		tile, err := tx.TileAt(1, 1, 0)
		if err != nil {
			return err
		}
		// Started at 4 HP, +1 sow = 5, +3 water = 8; watered=true; overuse=120 tenths.
		if tile.Building != "field" || tile.HP != 8 || !tile.Watered || tile.OveruseTenths != 120 {
			t.Fatalf("field after sow+water: b=%q hp=%d watered=%v overuse=%d", tile.Building, tile.HP, tile.Watered, tile.OveruseTenths)
		}
		// pot_water returned empty pot.
		inv, _, err := loadItemMap(tx, aliceID)
		if err != nil {
			return err
		}
		if inv["pot"] != 1 || inv["pot_water"] != 0 || inv["wheat"] != 1 {
			t.Fatalf("inv after sow+water: %+v", inv)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify sow+water: %v", err)
	}

	// 4. Harvest in Autumn using sickle_stone (harvest+ -> 8 AP), depleting field (8 HP) and removing building.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.ChangeAP(aliceID, 100000, 0, 100000, nil); err != nil {
			return err
		}
		_, err := ExecuteAction(tx, d, autumnNow, rng, aliceID, "field_harvest", ActionParams{Item: "sickle_stone"})
		return err
	})
	if err != nil {
		t.Fatalf("field_harvest: %v", err)
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		tile, err := tx.TileAt(1, 1, 0)
		if err != nil {
			return err
		}
		if tile.Building != "" {
			t.Fatalf("expected field removed after full harvest, still %q (hp=%d)", tile.Building, tile.HP)
		}
		alice, err := tx.CharacterByID(aliceID)
		if err != nil {
			return err
		}
		if alice.APMilli != 92000 {
			t.Fatalf("expected 8 AP spent with harvest+ sickle_stone, got ap_milli=%d", alice.APMilli)
		}
		inv, _, err := loadItemMap(tx, aliceID)
		if err != nil {
			return err
		}
		if inv["wheat"] != 9 { // 1 remaining + 8 harvested
			t.Fatalf("wheat after harvest: got %d, want 9", inv["wheat"])
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify harvest: %v", err)
	}
}
