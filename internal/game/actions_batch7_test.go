// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

func TestBuyAndSellSkills(t *testing.T) {
	d := loadTestData(t)
	st := openTestStore(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	rng := NewRand(404)

	// Find a root skill with at least one child in the wanderer tree.
	tree := d.SkillTrees["wanderer"]
	var rootID, childID string
	for _, n := range tree.Skills {
		if len(n.Children) > 0 {
			rootID = n.ID
			childID = n.Children[0].ID
			break
		}
	}
	if rootID == "" || childID == "" {
		t.Fatalf("expected wanderer tree to have a root skill with a child")
	}

	var aliceID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 1, Y: 1, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		// Give 150 Wanderer XP (enough for 60 + 90).
		return tx.GiveXP(aliceID, "wanderer", 150)
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	// Buying child before parent fails.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		return BuySkill(tx, d, now, rng, aliceID, childID)
	})
	if _, ok := AsUserError(err); !ok {
		t.Fatalf("expected prerequisite user error buying %s before %s, got %v", childID, rootID, err)
	}

	// Buy root (60 XP) then child (90 XP).
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := BuySkill(tx, d, now, rng, aliceID, rootID); err != nil {
			return err
		}
		return BuySkill(tx, d, now, rng, aliceID, childID)
	})
	if err != nil {
		t.Fatalf("buy root + child: %v", err)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		c, err := tx.CharacterByID(aliceID)
		if err != nil {
			return err
		}
		if c.Level != 3 || c.LevelWanderer != 2 || c.XPWanderer != 0 {
			t.Fatalf("after 2 buys: level=%d level_w=%d xp_w=%d", c.Level, c.LevelWanderer, c.XPWanderer)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify buys: %v", err)
	}

	// Selling root while child is owned must fail.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		return SellSkill(tx, d, now, rng, aliceID, rootID)
	})
	if _, ok := AsUserError(err); !ok {
		t.Fatalf("expected child-dependency error selling %s, got %v", rootID, err)
	}

	// Sell child, then sell root.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := SellSkill(tx, d, now, rng, aliceID, childID); err != nil {
			return err
		}
		return SellSkill(tx, d, now, rng, aliceID, rootID)
	})
	if err != nil {
		t.Fatalf("sell child + root: %v", err)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		c, err := tx.CharacterByID(aliceID)
		if err != nil {
			return err
		}
		skills, err := tx.CharacterSkills(aliceID)
		if err != nil {
			return err
		}
		if c.Level != 1 || c.LevelWanderer != 0 || c.XPWanderer != 0 || len(skills) != 0 {
			t.Fatalf("after sells: level=%d level_w=%d xp_w=%d skills=%v", c.Level, c.LevelWanderer, c.XPWanderer, skills)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify sells: %v", err)
	}
}
