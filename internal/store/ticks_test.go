// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package store_test

import (
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

func TestTickStoreQueries(t *testing.T) {
	st := openTestStore(t)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	err := st.Update(t.Context(), func(tx *store.Tx) error {
		p1, err := tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 0, Y: 0, Z: 0, Now: now.Add(-1 * time.Hour),
		})
		if err != nil {
			return err
		}
		p2, err := tx.CreateCharacter(store.NewCharacter{
			Slug: "bob", Name: "Bob", Email: "bob@example.com", X: 1, Y: 0, Z: 0, Now: now.Add(-48 * time.Hour),
		})
		if err != nil {
			return err
		}
		_ = tx.ChangeAP(p1, -20000, 0, 100000, nil)
		_ = tx.SetCharacterHP(p2, 0, &now)

		below, err := tx.PlayersBelowAP(100000)
		if err != nil || len(below) != 1 || below[0].ID != p1 {
			t.Errorf("PlayersBelowAP = %v, %v; want [p1]", below, err)
		}
		living, err := tx.LivingPlayers()
		if err != nil || len(living) != 1 || living[0].ID != p1 {
			t.Errorf("LivingPlayers = %v, %v; want [p1]", living, err)
		}
		activeLiving, err := tx.ActiveLivingPlayers(now.Add(-24 * time.Hour))
		if err != nil || len(activeLiving) != 1 || activeLiving[0].ID != p1 {
			t.Errorf("ActiveLivingPlayers = %v, %v; want [p1]", activeLiving, err)
		}

		if err := tx.ApplyHungerLoss(p1, 2, 5, 4); err != nil {
			return err
		}
		c1, _ := tx.CharacterByID(p1)
		if c1.Hunger != 10 || c1.HP != 45 || c1.HPMax != 46 {
			t.Errorf("after ApplyHungerLoss: hunger=%d hp=%d hpMax=%d, want 10, 45, 46", c1.Hunger, c1.HP, c1.HPMax)
		}

		sid, err := tx.CreateSettlement(store.NewSettlement{
			Slug: "town", Name: "Town", X: 0, Y: 0, FounderID: p1, Now: now.Add(-48 * time.Hour),
		})
		if err != nil {
			return err
		}
		_ = tx.JoinSettlement(sid, p2, true, now.Add(-30*time.Hour))
		provs, err := tx.ProvisionalMembersJoinedBy(now.Add(-24 * time.Hour))
		if err != nil || len(provs) != 1 || provs[0].ID != p2 {
			t.Errorf("ProvisionalMembersJoinedBy = %v, %v; want [p2]", provs, err)
		}
		actMembers, err := tx.ActiveSettlementMembers(sid, now.Add(-24*time.Hour))
		if err != nil || len(actMembers) != 1 || actMembers[0].ID != p1 {
			t.Errorf("ActiveSettlementMembers = %v, %v; want [p1]", actMembers, err)
		}

		// Tile tick queries.
		_ = tx.UpsertTile(0, 0, 0, "grassland_1", "westwood")
		_ = tx.SetTileBuilding(0, 0, 0, "campfire", 10, false)
		_ = tx.AddTileItem(0, 0, 0, "stick", 3)
		_ = tx.IncrementTileSearches(0, 0, 0)

		_ = tx.UpsertTile(1, 0, 0, "grassland_1", "westwood")
		_ = tx.SetTileBuilding(1, 0, 0, "field", 20, false)
		_ = tx.SetTileWatered(1, 0, 0, true)
		_ = tx.AddTileOveruse(1, 0, 0, 10)

		fires, err := tx.TilesWithBuilding("campfire")
		if err != nil || len(fires) != 1 {
			t.Errorf("TilesWithBuilding(campfire) = %d, %v; want 1", len(fires), err)
		}
		blds, err := tx.ExteriorTilesWithBuildings()
		if err != nil || len(blds) != 2 {
			t.Errorf("ExteriorTilesWithBuildings = %d, %v; want 2", len(blds), err)
		}
		reg, err := tx.TilesByRegionZ("westwood", 0)
		if err != nil || len(reg) != 2 {
			t.Errorf("TilesByRegionZ = %d, %v; want 2", len(reg), err)
		}
		fields, err := tx.GrowingFields(4, 200)
		if err != nil || len(fields) != 1 {
			t.Errorf("GrowingFields = %d, %v; want 1", len(fields), err)
		}
		withItems, err := tx.TilesWithItems()
		if err != nil || len(withItems) != 1 {
			t.Errorf("TilesWithItems = %d, %v; want 1", len(withItems), err)
		}

		if err := tx.DecayTileOveruse(5); err != nil {
			return err
		}
		if err := tx.ClearAllTilesWatered(); err != nil {
			return err
		}
		if err := tx.ResetAllTileSearches(); err != nil {
			return err
		}
		t0, _ := tx.TileAt(0, 0, 0)
		t1, _ := tx.TileAt(1, 0, 0)
		if t0.Searches != 0 || t1.Watered || t1.OveruseTenths != 5 {
			t.Errorf("post-reset t0.Searches=%d t1.Watered=%t t1.Overuse=%d, want 0, false, 5",
				t0.Searches, t1.Watered, t1.OveruseTenths)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
