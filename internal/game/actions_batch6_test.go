// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

func TestSettlementFoundJoinKickAndKickOut(t *testing.T) {
	d := loadTestData(t)
	st := openTestStore(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	rng := NewRand(303)

	var aliceID, bobID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		// Create a 5x5 patch of grassland_1 in westwood with 3 huts within radius 2 of (20,20).
		for y := 18; y <= 22; y++ {
			for x := 18; x <= 22; x++ {
				if err := tx.UpsertTile(x, y, 0, "grassland_1", "westwood"); err != nil {
					return err
				}
			}
		}
		hutCoords := [][2]int{{19, 20}, {21, 20}, {20, 19}}
		for _, hc := range hutCoords {
			if err := tx.SetTileBuilding(hc[0], hc[1], 0, "hut", 35, false); err != nil {
				return err
			}
			if err := tx.UpsertTile(hc[0], hc[1], 1, "_interior_hut", "westwood"); err != nil {
				return err
			}
			if err := tx.SetTileBuilding(hc[0], hc[1], 1, "hut", 0, false); err != nil {
				return err
			}
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 20, Y: 20, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		bobID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "bob", Name: "Bob", Email: "bob@example.com", X: 20, Y: 20, Z: 0, Now: now,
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

	// Verify SettleView reports CanSettle == true (3 huts, 0 totems).
	err = st.View(t.Context(), func(tx *store.Tx) error {
		sv, err := LoadSettleView(tx, aliceID)
		if err != nil {
			return err
		}
		if !sv.CanSettle || sv.HutCount != 3 || sv.TotemCount != 0 {
			t.Fatalf("SettleView: %+v", sv)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("LoadSettleView: %v", err)
	}

	// Found "New Oakvale".
	var settlement *store.Settlement
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		settlement, err = FoundSettlement(tx, d, now, rng, aliceID, "New Oakvale")
		return err
	})
	if err != nil {
		t.Fatalf("FoundSettlement: %v", err)
	}
	if settlement.Slug != "new-oakvale" || settlement.LeaderID != aliceID {
		t.Fatalf("settlement = %+v", settlement)
	}

	// Verify HQ totem, radius-5 tile claims (including hut interior), and Alice's AP.
	err = st.View(t.Context(), func(tx *store.Tx) error {
		hq, err := tx.TileAt(20, 20, 0)
		if err != nil {
			return err
		}
		if hq.Building != "totem" || !hq.HQ || hq.SettlementID != settlement.ID {
			t.Fatalf("hq tile: %+v", hq)
		}
		hutInt, err := tx.TileAt(19, 20, 1)
		if err != nil {
			return err
		}
		if hutInt.SettlementID != settlement.ID {
			t.Fatalf("expected hut interior claimed by settlement %d, got %d", settlement.ID, hutInt.SettlementID)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify settle: %v", err)
	}

	// Bob joins the settlement at the totem (costs 25 AP, provisional).
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		_, err := ExecuteAction(tx, d, now, rng, bobID, "settlement_join", ActionParams{})
		return err
	})
	if err != nil {
		t.Fatalf("settlement_join: %v", err)
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		bob, err := tx.CharacterByID(bobID)
		if err != nil {
			return err
		}
		if bob.SettlementID != settlement.ID || !bob.SettlementProvisional || bob.APMilli != 75000 {
			t.Fatalf("bob after join: sid=%d prov=%v ap=%d", bob.SettlementID, bob.SettlementProvisional, bob.APMilli)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify join: %v", err)
	}

	// Daze Bob, then Alice (leader) kicks Bob from settlement at totem.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.SetCharacterHP(bobID, 0, &now); err != nil {
			return err
		}
		_, err := ExecuteAction(tx, d, now, rng, aliceID, "settlement_kick", ActionParams{TargetID: bobID})
		return err
	})
	if err != nil {
		t.Fatalf("settlement_kick: %v", err)
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		bob, err := tx.CharacterByID(bobID)
		if err != nil {
			return err
		}
		if bob.SettlementID != 0 {
			t.Fatalf("expected bob removed from settlement, got sid=%d", bob.SettlementID)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify settlement_kick: %v", err)
	}

	// Put Alice and dazed Bob inside hut (19,20,1), then Alice kicks Bob outside.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpdateCharacterPos(aliceID, 19, 20, 1); err != nil {
			return err
		}
		if err := tx.UpdateCharacterPos(bobID, 19, 20, 1); err != nil {
			return err
		}
		_, err := ExecuteAction(tx, d, now, rng, aliceID, "kick_out", ActionParams{TargetID: bobID})
		return err
	})
	if err != nil {
		t.Fatalf("kick_out: %v", err)
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		bob, err := tx.CharacterByID(bobID)
		if err != nil {
			return err
		}
		if bob.Z != 0 {
			t.Fatalf("expected bob kicked outside (z=0), got z=%d", bob.Z)
		}
		msgs, err := tx.MessagesForRecipient(bobID, 0, 5)
		if err != nil {
			return err
		}
		if len(msgs) == 0 || msgs[0].Type != "kicked" {
			t.Fatalf("expected bob's latest msg to be 'kicked', got %+v", msgs)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify kick_out: %v", err)
	}
}
