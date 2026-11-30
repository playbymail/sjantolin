// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

func openTickTestEnv(t *testing.T) (*store.Store, *data.Data) {
	t.Helper()
	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.InitSchema(t.Context()); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}
	return st, d
}

func mustCreatePlayer(t *testing.T, tx *store.Tx, name string, x, y, z int, now time.Time) *store.Character {
	t.Helper()
	id, err := tx.CreateCharacter(store.NewCharacter{
		Slug:         Slugify(name),
		Name:         name,
		Email:        Slugify(name) + "@example.com",
		PasswordHash: "hash",
		X:            x,
		Y:            y,
		Z:            z,
		Now:          now,
	})
	if err != nil {
		t.Fatalf("CreateCharacter(%s): %v", name, err)
	}
	c, err := tx.CharacterByID(id)
	if err != nil {
		t.Fatalf("CharacterByID(%d): %v", id, err)
	}
	return c
}

func TestTickRecoverAP(t *testing.T) {
	st, d := openTickTestEnv(t)
	now := time.Date(2026, 6, 1, 12, 10, 0, 0, time.UTC)

	var pNormal, pSpring, pCampfire, pDazed, pCap, pFull, creatureID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		_ = tx.UpsertTile(0, 0, 0, "grassland_1", "")
		_ = tx.UpsertTile(1, 0, 0, "hotspring", "")
		_ = tx.UpsertTile(2, 0, 0, "grassland_1", "")
		_ = tx.SetTileBuilding(2, 0, 0, "campfire", 10, false)

		pNormal = mustCreatePlayer(t, tx, "Normal", 0, 0, 0, now).ID
		_ = tx.ChangeAP(pNormal, -50000, 0, maxAPMilli, nil) // 50.0 AP

		pSpring = mustCreatePlayer(t, tx, "Spring", 1, 0, 0, now).ID
		_ = tx.ChangeAP(pSpring, -50000, 0, maxAPMilli, nil) // 50.0 AP

		pCampfire = mustCreatePlayer(t, tx, "Camper", 2, 0, 0, now).ID
		_ = tx.ChangeAP(pCampfire, -50000, 0, maxAPMilli, nil) // 50.0 AP

		pDazed = mustCreatePlayer(t, tx, "Dazed", 0, 0, 0, now).ID
		_ = tx.ChangeAP(pDazed, -50000, 0, maxAPMilli, nil)
		_ = tx.SetCharacterHP(pDazed, 0, &now)

		pCap = mustCreatePlayer(t, tx, "NearCap", 0, 0, 0, now).ID
		_ = tx.ChangeAP(pCap, -200, 0, maxAPMilli, nil) // 99.8 AP

		pFull = mustCreatePlayer(t, tx, "Full", 0, 0, 0, now).ID // 100.0 AP

		var err error
		creatureID, err = tx.CreateCreature(store.NewCreature{
			CreatureType: "boar", Name: "wild boar", X: 0, Y: 0, Z: 0, HP: 20, Now: now,
		})
		if err != nil {
			return err
		}
		_ = tx.ChangeAP(creatureID, -50000, 0, maxAPMilli, nil)

		got, err := TickRecoverAP(tx, d, now)
		if err != nil {
			return err
		}
		if got != 5 {
			t.Errorf("APRecovered = %d, want 5", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	_ = st.View(t.Context(), func(tx *store.Tx) error {
		checkAP := func(name string, id, wantMilli int) {
			t.Helper()
			c, err := tx.CharacterByID(id)
			if err != nil {
				t.Fatalf("load %s: %v", name, err)
			}
			if c.APMilli != wantMilli {
				t.Errorf("%s APMilli = %d, want %d", name, c.APMilli, wantMilli)
			}
		}
		checkAP("Normal (3.0/hr -> +500)", pNormal, 50500)
		checkAP("Spring (3.5/hr -> +583)", pSpring, 50583)
		checkAP("Campfire (3.5/hr -> +583)", pCampfire, 50583)
		checkAP("Dazed (1.0/hr -> +167)", pDazed, 50167)
		checkAP("NearCap (capped at 100000)", pCap, 100000)
		checkAP("Full (unchanged)", pFull, 100000)
		checkAP("Creature (excluded)", creatureID, 50000)
		return nil
	})
}

func TestTickMoveCreatures(t *testing.T) {
	st, d := openTickTestEnv(t)
	now := time.Date(2026, 6, 1, 12, 10, 0, 0, time.UTC)
	rng := NewRand(42)

	var boarID, hiveID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		// Boar at (0,0) surrounded by ocean except one forest tile at (1,0).
		_ = tx.UpsertTile(0, 0, 0, "forest_2", "")
		_ = tx.UpsertTile(1, 0, 0, "forest_3", "")
		_ = tx.UpsertTile(-1, 0, 0, "sea_deep", "")
		_ = tx.UpsertTile(0, 1, 0, "sea_deep", "")

		var err error
		boarID, err = tx.CreateCreature(store.NewCreature{
			CreatureType: "boar", Name: "wild boar", X: 0, Y: 0, Z: 0, HP: 20, Now: now,
		})
		if err != nil {
			return err
		}
		hiveID, err = tx.CreateCreature(store.NewCreature{
			CreatureType: "beehive", Name: "beehive", X: 0, Y: 0, Z: 0, HP: 20, Now: now,
		})
		if err != nil {
			return err
		}

		moved, err := TickMoveCreatures(tx, d, now, rng)
		if err != nil {
			return err
		}
		if moved != 1 {
			t.Errorf("CreaturesMoved = %d, want 1", moved)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	_ = st.View(t.Context(), func(tx *store.Tx) error {
		boar, _ := tx.CharacterByID(boarID)
		if boar.X != 1 || boar.Y != 0 {
			t.Errorf("boar pos = (%d,%d), want (1,0) habitable forest", boar.X, boar.Y)
		}
		hive, _ := tx.CharacterByID(hiveID)
		if hive.X != 0 || hive.Y != 0 {
			t.Errorf("beehive pos = (%d,%d), want (0,0) immobile", hive.X, hive.Y)
		}
		return nil
	})
}

func TestTickCheckSettlementMembership(t *testing.T) {
	st, _ := openTickTestEnv(t)
	now := time.Date(2026, 6, 2, 12, 0, 0, 0, time.UTC)
	rng := NewRand(7)

	var sid, founderID, oldProvID, newProvID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		founderID = mustCreatePlayer(t, tx, "Founder", 0, 0, 0, now.Add(-48*time.Hour)).ID
		oldProvID = mustCreatePlayer(t, tx, "OldProv", 0, 0, 0, now.Add(-25*time.Hour)).ID
		newProvID = mustCreatePlayer(t, tx, "NewProv", 0, 0, 0, now.Add(-12*time.Hour)).ID

		var err error
		sid, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "oakvale", Name: "Oakvale", X: 0, Y: 0, FounderID: founderID, Now: now.Add(-48 * time.Hour),
		})
		if err != nil {
			return err
		}
		if err := tx.JoinSettlement(sid, oldProvID, true, now.Add(-25*time.Hour)); err != nil {
			return err
		}
		if err := tx.JoinSettlement(sid, newProvID, true, now.Add(-12*time.Hour)); err != nil {
			return err
		}

		promoted, err := TickCheckSettlementMembership(tx, now, rng)
		if err != nil {
			return err
		}
		if promoted != 1 {
			t.Errorf("MembersPromoted = %d, want 1", promoted)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	_ = st.View(t.Context(), func(tx *store.Tx) error {
		oldP, _ := tx.CharacterByID(oldProvID)
		if oldP.SettlementProvisional {
			t.Error("OldProv should no longer be provisional")
		}
		newP, _ := tx.CharacterByID(newProvID)
		if !newP.SettlementProvisional {
			t.Error("NewProv should still be provisional")
		}
		members, _ := tx.SettlementMembers(sid)
		for _, m := range members {
			if m.CharacterID == oldProvID && m.Provisional {
				t.Error("settlement_members row for OldProv still provisional")
			}
			if m.CharacterID == newProvID && !m.Provisional {
				t.Error("settlement_members row for NewProv should stay provisional")
			}
		}
		msgs, _ := tx.MessagesForRecipient(founderID, 0, 10)
		if len(msgs) != 1 || msgs[0].Type != "nonprovisional" {
			t.Errorf("founder messages = %+v, want 1 nonprovisional", msgs)
		}
		return nil
	})
}

func TestTickDiminishCampfires(t *testing.T) {
	st, d := openTickTestEnv(t)
	now := time.Date(2026, 6, 1, 13, 0, 0, 0, time.UTC)
	rng := NewRand(9)

	var pBright, pLow, pDying int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		_ = tx.UpsertTile(0, 0, 0, "grassland_1", "")
		_ = tx.SetTileBuilding(0, 0, 0, "campfire", 10, false)
		pBright = mustCreatePlayer(t, tx, "Bright", 0, 0, 0, now).ID

		_ = tx.UpsertTile(1, 0, 0, "grassland_1", "")
		_ = tx.SetTileBuilding(1, 0, 0, "campfire", 5, false)
		pLow = mustCreatePlayer(t, tx, "Low", 1, 0, 0, now).ID

		_ = tx.UpsertTile(2, 0, 0, "grassland_1", "")
		_ = tx.SetTileBuilding(2, 0, 0, "campfire", 1, false)
		pDying = mustCreatePlayer(t, tx, "Dying", 2, 0, 0, now).ID
		_ = tx.UpdateCharacterRecovery(pDying, 3500)

		dim, dest, err := TickDiminishCampfires(tx, d, now, rng)
		if err != nil {
			return err
		}
		if dim != 2 || dest != 1 {
			t.Errorf("diminished=%d destroyed=%d, want 2, 1", dim, dest)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	_ = st.View(t.Context(), func(tx *store.Tx) error {
		t0, _ := tx.TileAt(0, 0, 0)
		if t0.HP != 9 || t0.Building != "campfire" {
			t.Errorf("t0 = %+v, want campfire hp=9", t0)
		}
		if msgs, _ := tx.MessagesForRecipient(pBright, 0, 10); len(msgs) != 0 {
			t.Errorf("pBright messages = %d, want 0", len(msgs))
		}

		t1, _ := tx.TileAt(1, 0, 0)
		if t1.HP != 4 || t1.Building != "campfire" {
			t.Errorf("t1 = %+v, want campfire hp=4", t1)
		}
		if msgs, _ := tx.MessagesForRecipient(pLow, 0, 10); len(msgs) != 1 || msgs[0].Type != "campfire_low" {
			t.Errorf("pLow messages = %+v, want 1 campfire_low", msgs)
		}

		t2, _ := tx.TileAt(2, 0, 0)
		if t2.Building != "" || t2.HP != 0 {
			t.Errorf("t2 = %+v, want cleared building", t2)
		}
		if msgs, _ := tx.MessagesForRecipient(pDying, 0, 10); len(msgs) != 1 || msgs[0].Type != "campfire_destroyed" {
			t.Errorf("pDying messages = %+v, want 1 campfire_destroyed", msgs)
		}
		cDying, _ := tx.CharacterByID(pDying)
		if cDying.RecoveryMilli != 3000 {
			t.Errorf("pDying recovery = %d, want 3000 after campfire extinguished", cDying.RecoveryMilli)
		}
		return nil
	})
}

func TestTickDrown(t *testing.T) {
	st, d := openTickTestEnv(t)
	now := time.Date(2026, 6, 1, 14, 0, 0, 0, time.UTC)
	rng := NewRand(11)

	var pDeepSwim, pShallowNoSwim, pShallowSwim, pLand, creatureID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		_ = tx.UpsertTile(0, 0, 0, "sea_deep", "")
		_ = tx.UpsertTile(1, 0, 0, "lake_shallow", "")
		_ = tx.UpsertTile(2, 0, 0, "grassland_1", "")

		pDeepSwim = mustCreatePlayer(t, tx, "DeepSwim", 0, 0, 0, now).ID
		_ = tx.AddSkill(pDeepSwim, "swimming")

		pShallowNoSwim = mustCreatePlayer(t, tx, "Sinker", 1, 0, 0, now).ID
		_ = tx.SetCharacterHP(pShallowNoSwim, 5, nil)

		pShallowSwim = mustCreatePlayer(t, tx, "Swimmer", 1, 0, 0, now).ID
		_ = tx.AddSkill(pShallowSwim, "swimming")

		pLand = mustCreatePlayer(t, tx, "Dry", 2, 0, 0, now).ID

		var err error
		creatureID, err = tx.CreateCreature(store.NewCreature{
			CreatureType: "goose", Name: "goose", X: 0, Y: 0, Z: 0, HP: 15, Now: now,
		})
		if err != nil {
			return err
		}

		drowned, err := TickDrown(tx, d, now, rng)
		if err != nil {
			return err
		}
		if drowned != 2 {
			t.Errorf("PlayersDrowned = %d, want 2", drowned)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	_ = st.View(t.Context(), func(tx *store.Tx) error {
		cDeep, _ := tx.CharacterByID(pDeepSwim)
		if cDeep.HP != 45 || cDeep.Deaths != 0 {
			t.Errorf("DeepSwim hp=%d deaths=%d, want 45, 0", cDeep.HP, cDeep.Deaths)
		}
		msgsDeep, _ := tx.MessagesForRecipient(pDeepSwim, 0, 10)
		if len(msgsDeep) != 1 || msgsDeep[0].Type != "drowning" {
			t.Fatalf("DeepSwim msgs = %+v, want 1 drowning", msgsDeep)
		}
		p, _ := DecodeMessagePayload(msgsDeep[0].PayloadJSON)
		if p.Damage != 5 || p.Kill {
			t.Errorf("DeepSwim payload = %+v, want damage=5 kill=false", p)
		}

		cSink, _ := tx.CharacterByID(pShallowNoSwim)
		if cSink.HP != 0 || cSink.Deaths != 1 || cSink.LastDeath == nil {
			t.Errorf("Sinker hp=%d deaths=%d last_death=%v, want 0, 1, non-nil", cSink.HP, cSink.Deaths, cSink.LastDeath)
		}
		msgsSink, _ := tx.MessagesForRecipient(pShallowNoSwim, 0, 10)
		if len(msgsSink) != 1 {
			t.Fatalf("Sinker msgs = %d, want 1", len(msgsSink))
		}
		pSink, _ := DecodeMessagePayload(msgsSink[0].PayloadJSON)
		if !pSink.Kill {
			t.Errorf("Sinker payload.Kill = false, want true")
		}

		cSwim, _ := tx.CharacterByID(pShallowSwim)
		if cSwim.HP != 50 {
			t.Errorf("Swimmer hp = %d, want 50", cSwim.HP)
		}
		cLand, _ := tx.CharacterByID(pLand)
		if cLand.HP != 50 {
			t.Errorf("Dry hp = %d, want 50", cLand.HP)
		}
		cr, _ := tx.CharacterByID(creatureID)
		if cr.HP != 15 {
			t.Errorf("goose hp = %d, want 15", cr.HP)
		}
		return nil
	})
}

func TestTickHoldElections(t *testing.T) {
	st, _ := openTickTestEnv(t)
	now := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	rng := NewRand(13)

	var sMain, sVacant, sEmpty int
	var founderID, challengerID, voterID, provID, inactiveID, vacantWinnerID int

	err := st.Update(t.Context(), func(tx *store.Tx) error {
		// Settlement 1: active challenger beats founder; provisional & inactive votes ignored.
		founderID = mustCreatePlayer(t, tx, "Founder", 0, 0, 0, now.Add(-10*24*time.Hour)).ID
		challengerID = mustCreatePlayer(t, tx, "Challenger", 0, 0, 0, now.Add(-1*time.Hour)).ID
		voterID = mustCreatePlayer(t, tx, "Voter", 0, 0, 0, now.Add(-2*time.Hour)).ID
		provID = mustCreatePlayer(t, tx, "Prov", 0, 0, 0, now.Add(-1*time.Hour)).ID
		inactiveID = mustCreatePlayer(t, tx, "Inactive", 0, 0, 0, now.Add(-10*24*time.Hour)).ID

		var err error
		sMain, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "ironhold", Name: "Ironhold", X: 0, Y: 0, FounderID: founderID, Now: now.Add(-10 * 24 * time.Hour),
		})
		if err != nil {
			return err
		}
		_ = tx.JoinSettlement(sMain, challengerID, false, now.Add(-5*24*time.Hour))
		_ = tx.JoinSettlement(sMain, voterID, false, now.Add(-4*24*time.Hour))
		_ = tx.JoinSettlement(sMain, provID, true, now.Add(-2*time.Hour))
		_ = tx.JoinSettlement(sMain, inactiveID, false, now.Add(-6*24*time.Hour))

		// Founder votes for self (1 vote). Inactive & provisional also vote for founder (both ignored).
		_ = tx.VoteFor(sMain, founderID, founderID)
		_ = tx.VoteFor(sMain, inactiveID, founderID)
		_ = tx.VoteFor(sMain, provID, founderID)
		// Challenger + Voter vote for Challenger (2 active non-provisional votes).
		_ = tx.VoteFor(sMain, challengerID, challengerID)
		_ = tx.VoteFor(sMain, voterID, challengerID)

		// Settlement 2: vacant leader seat filled cleanly.
		vacantWinnerID = mustCreatePlayer(t, tx, "NewChief", 10, 0, 0, now.Add(-1*time.Hour)).ID
		sVacant, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "vacant", Name: "Vacant", X: 10, Y: 0, FounderID: vacantWinnerID, Now: now.Add(-3 * 24 * time.Hour),
		})
		if err != nil {
			return err
		}
		_ = tx.SetSettlementLeader(sVacant, 0)

		// Settlement 3: empty settlement (no members) must not crash.
		sEmpty, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "ghost", Name: "Ghost", X: 20, Y: 0, FounderID: 0, Now: now.Add(-3 * 24 * time.Hour),
		})
		if err != nil {
			return err
		}
		_ = sEmpty

		changed, err := TickHoldElections(tx, now, rng)
		if err != nil {
			return err
		}
		if changed != 2 {
			t.Errorf("ElectionsChanged = %d, want 2", changed)
		}

		// Second run immediately: incumbents hold seats, 0 changes.
		changed2, err := TickHoldElections(tx, now, rng)
		if err != nil {
			return err
		}
		if changed2 != 0 {
			t.Errorf("second ElectionsChanged = %d, want 0", changed2)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	_ = st.View(t.Context(), func(tx *store.Tx) error {
		sm, _ := tx.SettlementByID(sMain)
		if sm.LeaderID != challengerID {
			t.Errorf("Ironhold LeaderID = %d, want %d (Challenger)", sm.LeaderID, challengerID)
		}
		msgs, _ := tx.MessagesForRecipient(voterID, 0, 10)
		if len(msgs) != 1 || msgs[0].Type != "election" {
			t.Fatalf("voter messages = %+v, want 1 election", msgs)
		}
		p, _ := DecodeMessagePayload(msgs[0].PayloadJSON)
		if p.WinnerName != "Challenger" || p.LoserName != "Founder" {
			t.Errorf("election payload = %+v, want winner=Challenger loser=Founder", p)
		}

		sv, _ := tx.SettlementByID(sVacant)
		if sv.LeaderID != vacantWinnerID {
			t.Errorf("Vacant LeaderID = %d, want %d", sv.LeaderID, vacantWinnerID)
		}
		return nil
	})
}

func TestTickGrowFieldsAndRestoreSearchOdds(t *testing.T) {
	st, d := openTickTestEnv(t)

	err := st.Update(t.Context(), func(tx *store.Tx) error {
		// Unsown field (hp=4): should not grow.
		_ = tx.UpsertTile(0, 0, 0, "grassland_1", "")
		_ = tx.SetTileBuilding(0, 0, 0, "field", 4, false)
		_ = tx.AddTileOveruse(0, 0, 0, 12) // 1.2 overuse -> 0.7 (7 tenths)

		// Dry sown field (hp=10): +3 -> 13.
		_ = tx.UpsertTile(1, 0, 0, "grassland_1", "")
		_ = tx.SetTileBuilding(1, 0, 0, "field", 10, false)
		_ = tx.IncrementTileSearches(1, 0, 0)

		// Watered sown field (hp=195): +9 clamped to 200, watered cleared.
		_ = tx.UpsertTile(2, 0, 0, "grassland_1", "")
		_ = tx.SetTileBuilding(2, 0, 0, "field", 195, false)
		_ = tx.SetTileWatered(2, 0, 0, true)
		_ = tx.AddTileOveruse(2, 0, 0, 3) // 0.3 overuse -> clamped to 0

		grown, err := TickGrowFields(tx, d)
		if err != nil {
			return err
		}
		if grown != 2 {
			t.Errorf("FieldsGrown = %d, want 2", grown)
		}
		if err := TickRestoreSearchOdds(tx); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	_ = st.View(t.Context(), func(tx *store.Tx) error {
		t0, _ := tx.TileAt(0, 0, 0)
		if t0.HP != 4 || t0.OveruseTenths != 7 {
			t.Errorf("t0 hp=%d overuse=%d, want 4, 7", t0.HP, t0.OveruseTenths)
		}
		t1, _ := tx.TileAt(1, 0, 0)
		if t1.HP != 13 || t1.Searches != 0 {
			t.Errorf("t1 hp=%d searches=%d, want 13, 0", t1.HP, t1.Searches)
		}
		t2, _ := tx.TileAt(2, 0, 0)
		if t2.HP != 200 || t2.Watered || t2.OveruseTenths != 0 {
			t.Errorf("t2 hp=%d watered=%t overuse=%d, want 200, false, 0", t2.HP, t2.Watered, t2.OveruseTenths)
		}
		return nil
	})
}

func TestTickSpawnCreatures(t *testing.T) {
	st, d := openTickTestEnv(t)
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	rng := NewRand(17)

	err := st.Update(t.Context(), func(tx *store.Tx) error {
		// latis_plains spawns buffalo (1.4), sabretooth (0.2), mammoth (0.1) per 100 tiles.
		// With 5 tiles: ceil(1.4*0.05)=1 buffalo, ceil(0.2*0.05)=1 sabretooth (needs trees!), ceil(0.1*0.05)=1 mammoth.
		_ = tx.UpsertTile(0, 0, 0, "grassland_1", "latis_plains") // open
		_ = tx.UpsertTile(1, 0, 0, "grassland_1", "latis_plains") // open, has building -> skip
		_ = tx.SetTileBuilding(1, 0, 0, "hut", 50, false)
		_ = tx.UpsertTile(2, 0, 0, "forest_2", "latis_plains")  // trees
		_ = tx.UpsertTile(3, 0, 0, "grassland_1", "gods_glade") // no spawn table

		spawned1, err := TickSpawnCreatures(tx, d, now, rng)
		if err != nil {
			return err
		}
		if spawned1 != 3 {
			t.Errorf("first CreaturesSpawned = %d, want 3 (buffalo, mammoth, sabretooth)", spawned1)
		}

		// Running a second time should spawn 0 because region caps are met.
		spawned2, err := TickSpawnCreatures(tx, d, now, rng)
		if err != nil {
			return err
		}
		if spawned2 != 0 {
			t.Errorf("second CreaturesSpawned = %d, want 0", spawned2)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	_ = st.View(t.Context(), func(tx *store.Tx) error {
		creatures, _ := tx.AllCreatures()
		if len(creatures) != 3 {
			t.Fatalf("creatures count = %d, want 3", len(creatures))
		}
		for _, c := range creatures {
			if c.X == 1 && c.Y == 0 {
				t.Errorf("creature %s spawned on built tile (1,0)", c.CreatureType)
			}
			if c.CreatureType == "sabretooth" && (c.X != 2 || c.Y != 0) {
				t.Errorf("sabretooth spawned at (%d,%d), want forest tile (2,0)", c.X, c.Y)
			}
		}
		return nil
	})
}

func TestTickGrowTiles(t *testing.T) {
	st, d := openTickTestEnv(t)
	// Fixed dates: Summer (2013-01-09) has 0.30 grow odds for forest_2; Winter (2013-01-15) has 0.
	summer := time.Date(2013, 1, 9, 0, 0, 0, 0, time.UTC)
	winter := time.Date(2013, 1, 15, 0, 0, 0, 0, time.UTC)
	if Calendar(summer).Season != data.Summer || Calendar(winter).Season != data.Winter {
		t.Fatalf("calendar check failed: summer=%s winter=%s", Calendar(summer).Season, Calendar(winter).Season)
	}

	err := st.Update(t.Context(), func(tx *store.Tx) error {
		// 20 open forest_2 tiles and 5 forest_2 tiles with exterior-overriding walls.
		for x := range 20 {
			_ = tx.UpsertTile(x, 0, 0, "forest_2", "")
		}
		for x := range 5 {
			_ = tx.UpsertTile(x, 1, 0, "forest_2", "")
			_ = tx.SetTileBuilding(x, 1, 0, "wall", 100, false)
		}

		// Winter: nothing should grow.
		gWinter, err := TickGrowTiles(tx, d, winter, NewRand(1))
		if err != nil {
			return err
		}
		if gWinter != 0 {
			t.Errorf("winter TilesGrown = %d, want 0", gWinter)
		}

		// Summer: open forest_2 tiles grow to forest_3; walled tiles never grow.
		gSummer, err := TickGrowTiles(tx, d, summer, NewRand(1))
		if err != nil {
			return err
		}
		if gSummer == 0 {
			t.Error("summer TilesGrown = 0, expected some forest_2 tiles to grow")
		}
		for x := range 5 {
			tile, _ := tx.TileAt(x, 1, 0)
			if tile.Terrain != "forest_2" {
				t.Errorf("walled tile (%d,1) grew to %q, should stay forest_2", x, tile.Terrain)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTickRotFood(t *testing.T) {
	st, d := openTickTestEnv(t)
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

	var pid int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		_ = tx.UpsertTile(0, 0, 0, "grassland_1", "")
		pid = mustCreatePlayer(t, tx, "Chef", 0, 0, 0, now).ID
		_ = tx.AddCharacterItem(pid, "bread", 200)
		_ = tx.AddCharacterItem(pid, "stick", 50)
		_ = tx.AddTileItem(0, 0, 0, "meat_raw", 200)
		_ = tx.AddTileItem(0, 0, 0, "rotten_food", 20)

		rotted, err := TickRotFood(tx, d, NewRand(23))
		if err != nil {
			return err
		}
		if rotted == 0 {
			t.Error("FoodRotted = 0, expected some food to rot out of 400 items")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	_ = st.View(t.Context(), func(tx *store.Tx) error {
		inv := make(map[string]int)
		items, _ := tx.CharacterItems(pid)
		for _, it := range items {
			inv[it.ItemID] = it.Count
		}
		if inv["bread"]+inv["rotten_food"] != 200 {
			t.Errorf("player bread(%d)+rotten(%d) != 200", inv["bread"], inv["rotten_food"])
		}
		if inv["rotten_food"] == 0 {
			t.Error("expected some player bread to rot")
		}
		if inv["stick"] != 50 {
			t.Errorf("non-food stick = %d, want 50", inv["stick"])
		}

		tinv := make(map[string]int)
		titems, _ := tx.TileItems(0, 0, 0)
		for _, it := range titems {
			tinv[it.ItemID] = it.Count
		}
		if tinv["meat_raw"]+tinv["rotten_food"] != 220 {
			t.Errorf("tile meat(%d)+rotten(%d) != 220", tinv["meat_raw"], tinv["rotten_food"])
		}
		return nil
	})
}

func TestTickStorms(t *testing.T) {
	st, d := openTickTestEnv(t)
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

	// Find a deterministic seed where the first Float64() < 0.1 (region hit by storm)
	// and IntN(15)-5 > 0 (positive damage).
	var chosenSeed uint64
	for seed := uint64(1); seed < 500; seed++ {
		r := NewRand(seed)
		if r.Float64() < stormRegionChance && r.IntN(15)-5 > 0 {
			chosenSeed = seed
			break
		}
	}
	if chosenSeed == 0 {
		t.Fatal("failed to find storm seed")
	}

	var pOutside, pInside int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		// Hut with low HP=1 so any positive storm damage destroys it and ejects pInside.
		_ = tx.UpsertTile(0, 0, 0, "grassland_1", "westwood")
		if err := CreateBuilding(tx, &store.Tile{X: 0, Y: 0, Z: 0, Region: "westwood"}, d.Buildings["hut"], false); err != nil {
			return err
		}
		_ = tx.SetTileBuilding(0, 0, 0, "hut", 1, false)
		pOutside = mustCreatePlayer(t, tx, "Outside", 0, 0, 0, now).ID
		pInside = mustCreatePlayer(t, tx, "Inside", 0, 0, 1, now).ID

		// HQ totem in same region: must be immune.
		_ = tx.UpsertTile(1, 0, 0, "grassland_1", "westwood")
		_ = tx.SetTileBuilding(1, 0, 0, "totem", 1, true)

		// Cave (no_storm_damage): must be immune.
		_ = tx.UpsertTile(2, 0, 0, "grassland_1", "westwood")
		_ = tx.SetTileBuilding(2, 0, 0, "cave", 1, false)

		hit, destroyed, err := TickStorms(tx, d, now, NewRand(chosenSeed))
		if err != nil {
			return err
		}
		if hit != 1 || destroyed != 1 {
			t.Errorf("storm hit=%d destroyed=%d, want 1, 1", hit, destroyed)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	_ = st.View(t.Context(), func(tx *store.Tx) error {
		t0, _ := tx.TileAt(0, 0, 0)
		if t0.Building != "" {
			t.Errorf("hut still standing: %+v", t0)
		}
		if _, err := tx.TileAt(0, 0, 1); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("hut interior tile should be deleted, err=%v", err)
		}
		cIn, _ := tx.CharacterByID(pInside)
		if cIn.Z != 0 {
			t.Errorf("pInside Z = %d, want 0 after storm destroyed hut", cIn.Z)
		}
		if msgs, _ := tx.MessagesForRecipient(pOutside, 0, 10); len(msgs) != 1 || msgs[0].Type != "storm_damage_building_exterior" {
			t.Errorf("pOutside msgs = %+v, want storm_damage_building_exterior", msgs)
		}
		if msgs, _ := tx.MessagesForRecipient(pInside, 0, 10); len(msgs) != 1 || msgs[0].Type != "storm_damage_building_interior" {
			t.Errorf("pInside msgs = %+v, want storm_damage_building_interior", msgs)
		}

		tHQ, _ := tx.TileAt(1, 0, 0)
		if tHQ.Building != "totem" || tHQ.HP != 1 {
			t.Errorf("HQ totem was damaged: %+v", tHQ)
		}
		tCave, _ := tx.TileAt(2, 0, 0)
		if tCave.Building != "cave" || tCave.HP != 1 {
			t.Errorf("cave was damaged: %+v", tCave)
		}
		return nil
	})
}

func TestTickDecayDroppedItems(t *testing.T) {
	st, d := openTickTestEnv(t)

	err := st.Update(t.Context(), func(tx *store.Tx) error {
		// Exterior tile: items decay.
		_ = tx.UpsertTile(0, 0, 0, "grassland_1", "")
		_ = tx.AddTileItem(0, 0, 0, "stone", 100)

		// Cottage interior (_interior_cottage has inventory_doesnt_decay): items preserved.
		_ = tx.UpsertTile(1, 0, 0, "grassland_1", "")
		if err := CreateBuilding(tx, &store.Tile{X: 1, Y: 0, Z: 0}, d.Buildings["cottage"], false); err != nil {
			return err
		}
		_ = tx.AddTileItem(1, 0, 1, "stone", 100)

		decayed, err := TickDecayDroppedItems(tx, d, NewRand(29))
		if err != nil {
			return err
		}
		if decayed == 0 {
			t.Error("ItemsDecayed = 0, expected some exterior items to decay")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	_ = st.View(t.Context(), func(tx *store.Tx) error {
		extItems, _ := tx.TileItems(0, 0, 0)
		if len(extItems) != 1 || extItems[0].Count >= 100 {
			t.Errorf("exterior items = %+v, expected count < 100", extItems)
		}
		intItems, _ := tx.TileItems(1, 0, 1)
		if len(intItems) != 1 || intItems[0].Count != 100 {
			t.Errorf("cottage interior items = %+v, want count == 100", intItems)
		}
		return nil
	})
}

func TestTickHunger(t *testing.T) {
	st, d := openTickTestEnv(t)
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	rng := NewRand(31)

	var pFed, pNormal, pStarving, pFloor, pInactive, pDazed, creatureID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		// Active with food: auto-eats even though hunger=12.
		pFed = mustCreatePlayer(t, tx, "Fed", 0, 0, 0, now.Add(-1*time.Hour)).ID
		_ = tx.AddCharacterItem(pFed, "bread", 2)

		// Active without food, hunger=12 -> hunger=11, HP unchanged.
		pNormal = mustCreatePlayer(t, tx, "Hungry1", 0, 0, 0, now.Add(-1*time.Hour)).ID

		// Active without food, hunger=0, hp=50, hp_max=50 -> hp=45, hp_max=46.
		pStarving = mustCreatePlayer(t, tx, "Starving", 0, 0, 0, now.Add(-1*time.Hour)).ID
		_ = tx.UpdateCharacterFood(pStarving, 50, 0)

		// Active without food, hunger=0, hp=3, hp_max=12 -> hp=0, hp_max=10 (bounded).
		pFloor = mustCreatePlayer(t, tx, "Floor", 0, 0, 0, now.Add(-1*time.Hour)).ID
		_ = tx.UpdateCharacterFood(pFloor, 12, 0)
		_ = tx.SetCharacterHP(pFloor, 3, nil)

		// Inactive (>24h): untouched.
		pInactive = mustCreatePlayer(t, tx, "Inactive", 0, 0, 0, now.Add(-25*time.Hour)).ID

		// Dazed (hp=0): untouched.
		pDazed = mustCreatePlayer(t, tx, "Dazed", 0, 0, 0, now.Add(-1*time.Hour)).ID
		_ = tx.SetCharacterHP(pDazed, 0, &now)

		// Creature: untouched.
		var err error
		creatureID, err = tx.CreateCreature(store.NewCreature{
			CreatureType: "boar", Name: "wild boar", X: 0, Y: 0, Z: 0, HP: 20, Now: now.Add(-1 * time.Hour),
		})
		if err != nil {
			return err
		}

		ate, hungered, err := TickHunger(tx, d, now, rng)
		if err != nil {
			return err
		}
		if ate != 1 || hungered != 3 {
			t.Errorf("autoAte=%d hungered=%d, want 1, 3", ate, hungered)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	_ = st.View(t.Context(), func(tx *store.Tx) error {
		items, _ := tx.CharacterItems(pFed)
		if len(items) != 1 || items[0].ItemID != "bread" || items[0].Count != 1 {
			t.Errorf("pFed items = %+v, want 1 bread left", items)
		}
		msgs, _ := tx.MessagesForRecipient(pFed, 0, 10)
		if len(msgs) != 1 || msgs[0].Type != "autoeat" {
			t.Errorf("pFed msgs = %+v, want 1 autoeat", msgs)
		}

		cNorm, _ := tx.CharacterByID(pNormal)
		if cNorm.Hunger != 11 || cNorm.HP != 50 || cNorm.HPMax != 50 {
			t.Errorf("pNormal hunger=%d hp=%d hpMax=%d, want 11, 50, 50", cNorm.Hunger, cNorm.HP, cNorm.HPMax)
		}
		cStarv, _ := tx.CharacterByID(pStarving)
		if cStarv.Hunger != 0 || cStarv.HP != 45 || cStarv.HPMax != 46 {
			t.Errorf("pStarving hunger=%d hp=%d hpMax=%d, want 0, 45, 46", cStarv.Hunger, cStarv.HP, cStarv.HPMax)
		}
		cFloor, _ := tx.CharacterByID(pFloor)
		if cFloor.Hunger != 0 || cFloor.HP != 0 || cFloor.HPMax != 10 {
			t.Errorf("pFloor hunger=%d hp=%d hpMax=%d, want 0, 0, 10", cFloor.Hunger, cFloor.HP, cFloor.HPMax)
		}
		cInact, _ := tx.CharacterByID(pInactive)
		if cInact.Hunger != 12 {
			t.Errorf("pInactive hunger=%d, want 12", cInact.Hunger)
		}
		cDazed, _ := tx.CharacterByID(pDazed)
		if cDazed.Hunger != 12 {
			t.Errorf("pDazed hunger=%d, want 12", cDazed.Hunger)
		}
		cr, _ := tx.CharacterByID(creatureID)
		if cr.HP != 20 {
			t.Errorf("creature hp=%d, want 20", cr.HP)
		}
		return nil
	})
}

func TestRunTickDispatch(t *testing.T) {
	st, d := openTickTestEnv(t)
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

	for _, group := range AllTickGroups {
		rep, err := RunTick(t.Context(), st, d, now, NewRand(1), group)
		if err != nil {
			t.Fatalf("RunTick(%s): %v", group, err)
		}
		if rep.Group != group {
			t.Errorf("report.Group = %q, want %q", rep.Group, group)
		}
	}

	_, err := RunTick(context.Background(), st, d, now, NewRand(1), "weekly")
	if !errors.Is(err, ErrUnknownTickGroup) {
		t.Errorf("RunTick(weekly) err = %v, want ErrUnknownTickGroup", err)
	}
}

func TestBinomialRollBounds(t *testing.T) {
	rng := NewRand(1)
	for _, tc := range []struct {
		trials int
		p      float64
	}{
		{0, 0.5}, {-3, 0.5}, {10, 0}, {10, 1}, {1, 0.04}, {1000, 0.04}, {1001, 0.04}, {math.MaxInt32, 0.2},
	} {
		for range 50 {
			got := binomialRoll(rng, tc.trials, tc.p)
			if got < 0 || got > max(tc.trials, 0) {
				t.Fatalf("binomialRoll(%d, %v) = %d, out of range", tc.trials, tc.p, got)
			}
		}
	}
	if got := binomialRoll(rng, 10, 1); got != 10 {
		t.Errorf("binomialRoll(10, 1) = %d, want 10", got)
	}
}

// TestBinomialRollLargeStackIsFastAndUnbiased covers issue #8: a stack of
// 2^31-1 units must be rolled in constant time, with the binomial mean and
// spread preserved.
func TestBinomialRollLargeStackIsFastAndUnbiased(t *testing.T) {
	rng := NewRand(42)
	const trials = math.MaxInt32
	const rolls = 2000
	start := time.Now()
	var sum, sumSq float64
	for range rolls {
		k := float64(binomialRoll(rng, trials, foodRotChance))
		sum += k
		sumSq += k * k
	}
	if el := time.Since(start); el > time.Second {
		t.Fatalf("%d rolls of %d trials took %v", rolls, trials, el)
	}
	wantMean := trials * foodRotChance
	wantSD := math.Sqrt(wantMean * (1 - foodRotChance))
	mean := sum / rolls
	sd := math.Sqrt(sumSq/rolls - mean*mean)
	if math.Abs(mean-wantMean) > 5*wantSD/math.Sqrt(rolls) {
		t.Errorf("mean = %v, want %v ± %v", mean, wantMean, 5*wantSD/math.Sqrt(rolls))
	}
	if sd < 0.9*wantSD || sd > 1.1*wantSD {
		t.Errorf("sd = %v, want about %v", sd, wantSD)
	}
}

// TestTickDayHugeStack is the issue #8 reproduction: a day tick over a
// materialized stack of 2^31-1 food items must finish promptly.
func TestTickDayHugeStack(t *testing.T) {
	st, d := openTickTestEnv(t)
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	done := make(chan error, 1)
	go func() {
		done <- st.Update(context.Background(), func(tx *store.Tx) error {
			_ = tx.UpsertTile(0, 0, 0, "grassland_1", "")
			pid := mustCreatePlayer(t, tx, "Hoarder", 0, 0, 0, now).ID
			if err := tx.AddCharacterItem(pid, "bread", math.MaxInt32); err != nil {
				return err
			}
			if err := tx.AddTileItem(0, 0, 0, "meat_raw", math.MaxInt32); err != nil {
				return err
			}
			if _, err := TickRotFood(tx, d, NewRand(7)); err != nil {
				return err
			}
			_, err := TickDecayDroppedItems(tx, d, NewRand(7))
			return err
		})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("day tick rot/decay over a 2^31-1 stack did not finish within 10s")
	}
}
