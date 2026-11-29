// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.InitSchema(t.Context()); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}
	return st
}

func TestMoveDirectionsEnterExitAndBlocking(t *testing.T) {
	d := loadTestData(t)
	st := openTestStore(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	var aliceID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		for y := 9; y <= 11; y++ {
			for x := 9; x <= 11; x++ {
				if err := tx.UpsertTile(x, y, 0, "grassland_1", "westwood"); err != nil {
					return err
				}
			}
		}
		// Cliff to the north (blocked without mountaineering).
		if err := tx.UpsertTile(10, 9, 0, "cliff_face_low", "westwood"); err != nil {
			return err
		}
		// Hut at (10,10) with interior.
		if err := tx.SetTileBuilding(10, 10, 0, "hut", 35, false); err != nil {
			return err
		}
		if err := tx.UpsertTile(10, 10, 1, "_interior_hut", "westwood"); err != nil {
			return err
		}
		if err := tx.SetTileBuilding(10, 10, 1, "hut", 0, false); err != nil {
			return err
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 10, Y: 10, Z: 0, Now: now,
		})
		return err
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	// Blocked cliff north without mountaineering.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		return Move(tx, d, now, aliceID, "n")
	})
	if msg, ok := AsUserError(err); !ok || msg != "You cannot move there." {
		t.Fatalf("move onto cliff: got %v, want user error 'You cannot move there.'", err)
	}

	// Enter hut (z=0 -> z=1).
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		return Move(tx, d, now, aliceID, "enter")
	})
	if err != nil {
		t.Fatalf("enter hut: %v", err)
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		c, err := tx.CharacterByID(aliceID)
		if err != nil {
			return err
		}
		if c.Z != 1 || c.APMilli != 99000 {
			t.Fatalf("after enter: z=%d ap_milli=%d, want z=1 ap_milli=99000", c.Z, c.APMilli)
		}
		// Inside hut gives +0.5 AP/hr recovery (3.0 + 0.5 = 3.5 -> 3500).
		if c.RecoveryMilli != 3500 {
			t.Fatalf("after enter: recovery_milli=%d, want 3500", c.RecoveryMilli)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify enter: %v", err)
	}

	// Compass move while inside is rejected.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		return Move(tx, d, now, aliceID, "e")
	})
	if msg, ok := AsUserError(err); !ok || msg != "Invalid Direction" {
		t.Fatalf("compass move inside: got %v, want Invalid Direction", err)
	}

	// Exit hut (z=1 -> z=0) then move east.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := Move(tx, d, now, aliceID, "exit"); err != nil {
			return err
		}
		return Move(tx, d, now, aliceID, "e")
	})
	if err != nil {
		t.Fatalf("exit + move east: %v", err)
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		c, err := tx.CharacterByID(aliceID)
		if err != nil {
			return err
		}
		if c.X != 11 || c.Y != 10 || c.Z != 0 {
			t.Fatalf("after exit+e: pos=(%d,%d,%d), want (11,10,0)", c.X, c.Y, c.Z)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify move east: %v", err)
	}
}

func TestSearchShrinkAndAbandonedItems(t *testing.T) {
	d := loadTestData(t)
	st := openTestStore(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	var aliceID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		// forest_2 has high search odds (0.58 total) and shrinks to forest_1 at 18 searches.
		if err := tx.UpsertTile(5, 5, 0, "forest_2", "westwood"); err != nil {
			return err
		}
		// Bump searches to 17 so the next find triggers shrink to forest_1!
		for range 17 {
			if err := tx.IncrementTileSearches(5, 5, 0); err != nil {
				return err
			}
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 5, Y: 5, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		return tx.AddSkill(aliceID, "foraging")
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	// Search with seeded RNG until we hit an item (with 0.29 total odds, a few tries suffice).
	rng := NewRand(42)
	foundTerrain := false
	for range 20 {
		err = st.Update(t.Context(), func(tx *store.Tx) error {
			_, err := ExecuteAction(tx, d, now, rng, aliceID, "search", ActionParams{})
			return err
		})
		if err != nil {
			t.Fatalf("search: %v", err)
		}
		err = st.View(t.Context(), func(tx *store.Tx) error {
			tile, err := tx.TileAt(5, 5, 0)
			if err != nil {
				return err
			}
			if tile.Terrain == "forest_1" {
				foundTerrain = true
			}
			return nil
		})
		if err != nil {
			t.Fatalf("view tile: %v", err)
		}
		if foundTerrain {
			break
		}
	}
	if !foundTerrain {
		t.Fatalf("expected forest_2 to shrink to forest_1 after 18th find")
	}

	// Now drop an item on the exhausted tile (searches==18 => terrain odds 0) and search it up.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.AddCharacterItem(aliceID, "flint", 2); err != nil {
			return err
		}
		if _, err := ExecuteAction(tx, d, now, rng, aliceID, "drop", ActionParams{Item: "flint", Count: 2}); err != nil {
			return err
		}
		_, err := ExecuteAction(tx, d, now, rng, aliceID, "search", ActionParams{})
		return err
	})
	if err != nil {
		t.Fatalf("drop + search abandoned: %v", err)
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		msgs, err := tx.MessagesForRecipient(aliceID, 0, 5)
		if err != nil {
			return err
		}
		if len(msgs) == 0 || msgs[0].Type != "search" {
			t.Fatalf("expected latest message to be search, got %+v", msgs)
		}
		p, err := DecodeMessagePayload(msgs[0].PayloadJSON)
		if err != nil {
			return err
		}
		if !p.Abandoned || p.Item != "flint" || p.TotalOdds == nil {
			t.Fatalf("expected abandoned flint with foraging total_odds, got %+v", p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify abandoned search: %v", err)
	}
}

func TestGivePlayerAndStockpileActions(t *testing.T) {
	d := loadTestData(t)
	st := openTestStore(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	rng := NewRand(7)

	var aliceID, bobID, outsiderID, settlementID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(2, 2, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		if err := tx.SetTileBuilding(2, 2, 0, "stockpile", 40, false); err != nil {
			return err
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 2, Y: 2, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		bobID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "bob", Name: "Bob", Email: "bob@example.com", X: 2, Y: 2, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		outsiderID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "eve", Name: "Eve", Email: "eve@example.com", X: 2, Y: 2, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		settlementID, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "oakvale", Name: "Oakvale", X: 2, Y: 2, Region: "westwood", FounderID: aliceID, Now: now,
		})
		if err != nil {
			return err
		}
		if err := tx.SetTileSettlement(2, 2, 0, settlementID); err != nil {
			return err
		}
		return tx.AddCharacterItem(aliceID, "stick", 5)
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	// Alice gives 2 sticks to Bob.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		_, err := ExecuteAction(tx, d, now, rng, aliceID, "give_player", ActionParams{
			Item: "stick", Quantity: 2, TargetID: bobID,
		})
		return err
	})
	if err != nil {
		t.Fatalf("give_player: %v", err)
	}

	// Alice puts 3 sticks into stockpile.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		_, err := ExecuteAction(tx, d, now, rng, aliceID, "give_building", ActionParams{
			Item: "stick", Quantity: 3,
		})
		return err
	})
	if err != nil {
		t.Fatalf("give_building: %v", err)
	}

	// Eve (outsider) tries to take from guarded settlement stockpile -> blocked!
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		_, err := ExecuteAction(tx, d, now, rng, outsiderID, "take_building", ActionParams{
			Item: "stick", Quantity: 1,
		})
		return err
	})
	if msg, ok := AsUserError(err); !ok || msg != "You must belong to this settlement to do that." {
		t.Fatalf("guarded take_building by outsider: got %v, want membership error", err)
	}

	// Alice takes 2 sticks back (costs 2 AP).
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		_, err := ExecuteAction(tx, d, now, rng, aliceID, "take_building", ActionParams{
			Item: "stick", Quantity: 2,
		})
		return err
	})
	if err != nil {
		t.Fatalf("take_building by member: %v", err)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		alice, err := tx.CharacterByID(aliceID)
		if err != nil {
			return err
		}
		if alice.APMilli != 98000 {
			t.Fatalf("alice AP after take_building(2): got %d, want 98000", alice.APMilli)
		}
		inv, _, err := loadItemMap(tx, bobID)
		if err != nil {
			return err
		}
		if inv["stick"] != 2 {
			t.Fatalf("bob sticks: got %d, want 2", inv["stick"])
		}
		tileItems, err := tx.TileItems(2, 2, 0)
		if err != nil {
			return err
		}
		if len(tileItems) != 1 || tileItems[0].Count != 1 {
			t.Fatalf("stockpile remaining items: got %+v, want 1 stick", tileItems)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
}
