// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

func TestCombatPlayerCreatureAndBuilding(t *testing.T) {
	d := loadTestData(t)
	st := openTestStore(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	var aliceID, bobID, boarID, sid int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(10, 10, 0, "forest_1", "westwood"); err != nil {
			return err
		}
		if err := tx.SetTileBuilding(10, 10, 0, "hut", 5, false); err != nil {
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
		if err != nil {
			return err
		}
		bobID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "bob", Name: "Bob", Email: "bob@example.com", X: 10, Y: 10, Z: 0, Now: now,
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
		if err := tx.JoinSettlement(sid, bobID, true, now); err != nil {
			return err
		}
		// Give Bob 5 frags and 2 HP so one hit knocks him out and kicks him as provisional.
		if err := tx.AddCharacterKillsAndFrags(bobID, 0, 4); err != nil {
			return err
		}
		if err := tx.SetCharacterHP(bobID, 2, nil); err != nil {
			return err
		}
		// Give Alice a stone axe and butchering skill.
		if err := tx.AddCharacterItem(aliceID, "axe_stone", 1); err != nil {
			return err
		}
		if err := tx.AddSkill(aliceID, "butchering"); err != nil {
			return err
		}
		// Spawn a weak boar (2 HP) on the tile.
		boarID, err = tx.CreateCreature(store.NewCreature{
			CreatureType: "boar", Name: "wild boar", X: 10, Y: 10, Z: 0, HP: 2, Now: now,
		})
		return err
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	rng := NewRand(1)
	// Attack Bob until hit & knocked out.
	for range 20 {
		var bobHP int
		err = st.Update(t.Context(), func(tx *store.Tx) error {
			b, err := tx.CharacterByID(bobID)
			if err != nil {
				return err
			}
			bobHP = b.HP
			if bobHP <= 0 {
				return nil
			}
			_, err = ExecuteAction(tx, d, now, rng, aliceID, "attack_player", ActionParams{
				TargetID: bobID, Item: "axe_stone",
			})
			return err
		})
		if err != nil {
			t.Fatalf("attack bob: %v", err)
		}
		if bobHP <= 0 {
			break
		}
	}

	// Verify Bob is dazed, lost ceil(5/2)=3 frags, and was kicked from Oakvale.
	err = st.View(t.Context(), func(tx *store.Tx) error {
		bob, err := tx.CharacterByID(bobID)
		if err != nil {
			return err
		}
		alice, err := tx.CharacterByID(aliceID)
		if err != nil {
			return err
		}
		if bob.HP != 0 || bob.Deaths != 1 || bob.Frags != 2 || bob.SettlementID != 0 {
			t.Fatalf("bob after KO: hp=%d deaths=%d frags=%d sid=%d", bob.HP, bob.Deaths, bob.Frags, bob.SettlementID)
		}
		if alice.Kills != 1 || alice.Frags != 4 || alice.XPWarrior <= 0 {
			t.Fatalf("alice after KO: kills=%d frags=%d xp=%d", alice.Kills, alice.Frags, alice.XPWarrior)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify pvp: %v", err)
	}

	// Kill the boar and verify butcher loot (1 pelt, 4 meat_raw) and creature removal.
	for range 20 {
		var gone bool
		err = st.Update(t.Context(), func(tx *store.Tx) error {
			if _, err := tx.CharacterByID(boarID); err != nil {
				gone = true
				return nil
			}
			// Replenish weapon in case it broke.
			inv, _, _ := loadItemMap(tx, aliceID)
			if inv["axe_stone"] == 0 {
				_ = tx.AddCharacterItem(aliceID, "axe_stone", 1)
			}
			_, err := ExecuteAction(tx, d, now, rng, aliceID, "attack_player", ActionParams{
				TargetID: boarID, Item: "axe_stone",
			})
			return err
		})
		if err != nil {
			t.Fatalf("attack boar: %v", err)
		}
		if gone {
			break
		}
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		inv, _, err := loadItemMap(tx, aliceID)
		if err != nil {
			return err
		}
		if inv["pelt"] < 1 || inv["meat_raw"] < 4 {
			t.Fatalf("expected butcher loot (1 pelt, 4 meat_raw), got %+v", inv)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify boar loot: %v", err)
	}

	// Put Bob inside the hut (z=1), then let Alice destroy the hut (z=0) and verify Bob is kicked outside.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpdateCharacterPos(bobID, 10, 10, 1); err != nil {
			return err
		}
		return tx.AddCharacterItem(aliceID, "axe_stone", 1)
	})
	if err != nil {
		t.Fatalf("setup building destroy: %v", err)
	}
	for range 20 {
		var destroyed bool
		err = st.Update(t.Context(), func(tx *store.Tx) error {
			tile, err := tx.TileAt(10, 10, 0)
			if err != nil {
				return err
			}
			if tile.Building == "" {
				destroyed = true
				return nil
			}
			inv, _, _ := loadItemMap(tx, aliceID)
			if inv["axe_stone"] == 0 {
				_ = tx.AddCharacterItem(aliceID, "axe_stone", 1)
			}
			_, err = ExecuteAction(tx, d, now, rng, aliceID, "attack_building", ActionParams{
				Item: "axe_stone",
			})
			return err
		})
		if err != nil {
			t.Fatalf("attack_building: %v", err)
		}
		if destroyed {
			break
		}
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		bob, err := tx.CharacterByID(bobID)
		if err != nil {
			return err
		}
		if bob.Z != 0 {
			t.Fatalf("expected bob pushed outside after hut destroyed, got z=%d", bob.Z)
		}
		if _, err := tx.TileAt(10, 10, 1); err == nil {
			t.Fatalf("expected interior tile deleted")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify building destroy: %v", err)
	}
}

func TestUseItemsAndReviveSelf(t *testing.T) {
	d := loadTestData(t)
	st := openTestStore(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	rng := NewRand(13)

	var aliceID, bobID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(4, 4, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 4, Y: 4, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		bobID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "bob", Name: "Bob", Email: "bob@example.com", X: 4, Y: 4, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		// Alice is hungry (hunger=1, hp_max=45) and hurt (hp=30); Bob is dazed (hp=0).
		if err := tx.UpdateCharacterFood(aliceID, 45, 1); err != nil {
			return err
		}
		if err := tx.SetCharacterHP(aliceID, 30, nil); err != nil {
			return err
		}
		if err := tx.SetCharacterHP(bobID, 0, &now); err != nil {
			return err
		}
		if err := tx.AddCharacterItem(aliceID, "bread", 1); err != nil {
			return err
		}
		if err := tx.AddCharacterItem(aliceID, "thyme", 1); err != nil {
			return err
		}
		if err := tx.AddCharacterItem(aliceID, "poultice", 1); err != nil {
			return err
		}
		return tx.AddCharacterItem(aliceID, "ocarina", 1)
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	err = st.Update(t.Context(), func(tx *store.Tx) error {
		// Eat bread -> hunger 2, hp_max 48.
		if _, err := ExecuteAction(tx, d, now, rng, aliceID, "use_self", ActionParams{Item: "bread"}); err != nil {
			return err
		}
		// Heal self with thyme -> +5 HP (35).
		if _, err := ExecuteAction(tx, d, now, rng, aliceID, "use_self", ActionParams{Item: "thyme"}); err != nil {
			return err
		}
		// Play ocarina for Bob.
		if _, err := ExecuteAction(tx, d, now, rng, aliceID, "use_player", ActionParams{Item: "ocarina", TargetID: bobID}); err != nil {
			return err
		}
		// Revive Bob with poultice -> Bob becomes revivable with 10 HP.
		if _, err := ExecuteAction(tx, d, now, rng, aliceID, "use_player", ActionParams{Item: "poultice", TargetID: bobID}); err != nil {
			return err
		}
		// Bob revives himself for 0 AP.
		_, err := ExecuteAction(tx, d, now, rng, bobID, "revive_self", ActionParams{})
		return err
	})
	if err != nil {
		t.Fatalf("use + revive: %v", err)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		alice, err := tx.CharacterByID(aliceID)
		if err != nil {
			return err
		}
		bob, err := tx.CharacterByID(bobID)
		if err != nil {
			return err
		}
		if alice.HP != 35 || alice.HPMax != 48 || alice.Hunger != 2 || alice.Revives != 1 {
			t.Fatalf("alice state: hp=%d/%d hunger=%d revives=%d", alice.HP, alice.HPMax, alice.Hunger, alice.Revives)
		}
		if bob.HP != 10 || bob.RevivableHP != nil || bob.APMilli != 100000 {
			t.Fatalf("bob after healer revive_self: hp=%d revivable=%v ap=%d", bob.HP, bob.RevivableHP, bob.APMilli)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
}
