// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

func TestLoadGameViewExteriorAndInterior(t *testing.T) {
	d := loadTestData(t)
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.InitSchema(t.Context()); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	var aliceID, bobID int
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		// Create a 3x3 patch around (10,10) with a hut on (10,10) and forest to the east.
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
		if err := tx.UpsertTile(10, 10, 1, "_interior_hut", "westwood"); err != nil {
			return err
		}
		if err := tx.SetTileBuilding(10, 10, 1, "hut", 0, false); err != nil {
			return err
		}

		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 10, Y: 10, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		if err := tx.AddCharacterItem(aliceID, "ocarina", 1); err != nil {
			return err
		}
		if err := tx.AddCharacterItem(aliceID, "stick", 3); err != nil {
			return err
		}
		if err := tx.AddCharacterItem(aliceID, "axe_stone", 1); err != nil {
			return err
		}
		if err := tx.AddSkill(aliceID, "foraging"); err != nil {
			return err
		}

		bobID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "bob", Name: "Bob", Email: "bob@example.com", X: 10, Y: 10, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		// Inactive dazed player must be hidden from People.
		ghostID, err := tx.CreateCharacter(store.NewCharacter{
			Slug: "ghost", Name: "Ghost", Email: "ghost@example.com", X: 10, Y: 10, Z: 0, Now: now.Add(-10 * 24 * time.Hour),
		})
		if err != nil {
			return err
		}
		if err := tx.SetCharacterHP(ghostID, 0, nil); err != nil {
			return err
		}
		if _, err := tx.CreateCreature(store.NewCreature{
			CreatureType: "boar", Name: "Boar", X: 10, Y: 10, Z: 0, HP: 15, Now: now,
		}); err != nil {
			return err
		}
		_, err = tx.InsertMessage(store.ChatMessage{
			Tx: "tx1", Type: "craft", RecipientID: aliceID, Sent: now,
			PayloadJSON: `{"gives":{"items":{"staff":1}},"broken":["knife_flint"]}`,
		})
		return err
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Exterior view at (10,10,0).
	var gv *GameView
	err = st.View(t.Context(), func(tx *store.Tx) error {
		gv, err = LoadGameView(tx, d, now, aliceID)
		return err
	})
	if err != nil {
		t.Fatalf("LoadGameView exterior: %v", err)
	}

	if gv.Grid[2][2].Direction != "in" {
		t.Errorf("center direction = %q, want in", gv.Grid[2][2].Direction)
	}
	if gv.Grid[2][3].Direction != "e" || !gv.Grid[2][3].Passable {
		t.Errorf("east cell = %+v, want passable direction e", gv.Grid[2][3])
	}
	// Outer ring (0,0) missing from DB defaults to sea_deep (impassable without swimming).
	if gv.Grid[0][0].Terrain.ID != "sea_deep" {
		t.Errorf("missing exterior tile terrain = %q, want sea_deep", gv.Grid[0][0].Terrain.ID)
	}
	if len(gv.Center.People) != 1 || gv.Center.People[0].ID != bobID {
		t.Errorf("center people = %+v, want [Bob] only", gv.Center.People)
	}
	if len(gv.Center.Creatures) != 1 || gv.Center.Creatures[0].Creature.ID != "boar" {
		t.Errorf("center creatures = %+v, want [boar]", gv.Center.Creatures)
	}
	// Actions: dig (grassland_1 + foraging), search, repair (hut 35/50), attack_building, attack_player, use_player, give_player, use_self, craft, drop.
	if gv.Actions.Dig == nil || gv.Actions.Search == nil {
		t.Errorf("expected dig and search on grassland_1 with foraging")
	}
	if gv.Actions.Repair == nil || gv.Actions.AttackBuilding == nil {
		t.Errorf("expected repair and attack_building on damaged hut exterior")
	}
	if gv.Actions.AttackPlayer == nil || gv.Actions.UsePlayer == nil || gv.Actions.GivePlayer == nil {
		t.Errorf("expected target actions with Bob present")
	}
	if gv.Actions.UseSelf == nil || gv.Actions.Craft == nil || gv.Actions.Drop == nil {
		t.Errorf("expected self actions")
	}
	if len(gv.Messages) != 1 || len(gv.Messages[0].Payload.Broken.Items) != 1 || gv.Messages[0].Payload.Broken.Items[0] != "knife_flint" {
		t.Errorf("decoded craft message = %+v", gv.Messages)
	}

	// Move Alice inside the hut (z=1) and check interior view.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		return tx.UpdateCharacterPos(aliceID, 10, 10, 1)
	})
	if err != nil {
		t.Fatalf("move inside: %v", err)
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		gv, err = LoadGameView(tx, d, now, aliceID)
		return err
	})
	if err != nil {
		t.Fatalf("LoadGameView interior: %v", err)
	}
	if gv.Grid[2][2].Direction != "out" {
		t.Errorf("interior center direction = %q, want out", gv.Grid[2][2].Direction)
	}
	if gv.Grid[0][0].Terrain.ID != "nothing" {
		t.Errorf("missing interior tile terrain = %q, want nothing", gv.Grid[0][0].Terrain.ID)
	}
	if gv.Exterior == nil || gv.Exterior.HP != 35 {
		t.Errorf("interior exterior ref = %+v, want HP=35", gv.Exterior)
	}
	if gv.Recovery != 3.5 {
		t.Errorf("interior hut recovery = %v, want 3.5", gv.Recovery)
	}
	if gv.Actions.AttackBuilding != nil || gv.Actions.Repair != nil {
		t.Errorf("attack_building and repair should not appear on z=1")
	}
}

func TestReviveSelfStates(t *testing.T) {
	d := loadTestData(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	grass := &store.Tile{X: 1, Y: 1, Z: 0, Terrain: "grassland_1"}
	hospital := &store.Tile{X: 1, Y: 1, Z: 1, Terrain: "_interior_hospital", Building: "hospital", SettlementID: 3}

	// Case 1: recently dazed -> TooSoon.
	recent := now.Add(-2 * time.Hour)
	a := ComputeAvailableActions(ActionInput{
		Data:      d,
		Now:       now,
		Character: &store.Character{HP: 0, LastDeath: &recent},
		Tile:      grass,
	})
	if a.ReviveSelf == nil || !a.ReviveSelf.TooSoon {
		t.Fatalf("recent death: ReviveSelf = %+v, want TooSoon", a.ReviveSelf)
	}

	// Case 2: revivable by healer -> 0 AP with healer HP even if recently dazed.
	revHP := 25
	a = ComputeAvailableActions(ActionInput{
		Data:      d,
		Now:       now,
		Character: &store.Character{HP: 0, LastDeath: &recent, RevivableHP: &revHP},
		Tile:      grass,
	})
	if a.ReviveSelf == nil || a.ReviveSelf.AP != 0 || a.ReviveSelf.StartingHP != 25 {
		t.Fatalf("revivable: ReviveSelf = %+v, want AP=0 StartingHP=25", a.ReviveSelf)
	}

	// Case 3: >24h in own settlement hospital with hospitaller + medicine -> 12 AP, 30 HP.
	old := now.Add(-30 * time.Hour)
	a = ComputeAvailableActions(ActionInput{
		Data:      d,
		Now:       now,
		Character: &store.Character{HP: 0, LastDeath: &old, SettlementID: 3},
		Skills:    map[string]bool{"hospitaller": true, "medicine": true},
		Tile:      hospital,
	})
	if a.ReviveSelf == nil || a.ReviveSelf.AP != 12 || a.ReviveSelf.StartingHP != 30 {
		t.Fatalf("hospital revive: ReviveSelf = %+v, want AP=12 StartingHP=30", a.ReviveSelf)
	}

	// Case 4: >24h in foreign settlement -> InInhospitableSettlement.
	a = ComputeAvailableActions(ActionInput{
		Data:      d,
		Now:       now,
		Character: &store.Character{HP: 0, LastDeath: &old, SettlementID: 99},
		Tile:      hospital,
	})
	if a.ReviveSelf == nil || !a.ReviveSelf.InInhospitableSettlement {
		t.Fatalf("foreign settlement: ReviveSelf = %+v, want InInhospitableSettlement", a.ReviveSelf)
	}
}
