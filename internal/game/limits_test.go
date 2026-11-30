// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"strings"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

func TestTooLongCountsCharacters(t *testing.T) {
	for _, tc := range []struct {
		s    string
		max  int
		want bool
	}{
		{"", 3, false},
		{"abc", 3, false},
		{"abcd", 3, true},
		{"ééé", 3, false}, // 6 bytes, 3 characters
		{"éééé", 3, true},
	} {
		if got := tooLong(tc.s, tc.max); got != tc.want {
			t.Errorf("tooLong(%q, %d) = %t, want %t", tc.s, tc.max, got, tc.want)
		}
	}
}

// TestFreeTextLimits checks that chat, building writing, bios, and settlement
// descriptions accept text at their limit and refuse text past it without
// storing anything or charging AP.
func TestFreeTextLimits(t *testing.T) {
	d := loadTestData(t)
	st := openTestStore(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	rng := NewRand(7)

	var aliceID, settlementID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(10, 10, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		if err := tx.SetTileBuilding(10, 10, 0, "signpost", 20, false); err != nil {
			return err
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 10, Y: 10, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		settlementID, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "oakvale", Name: "Oakvale", X: 10, Y: 10, Region: "westwood", FounderID: aliceID, Now: now,
		})
		if err != nil {
			return err
		}
		return tx.AddCharacterItem(aliceID, "axe_hand", 1)
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	// wantRefused runs fn in a transaction and checks it fails with msg.
	wantRefused := func(name, msg string, fn func(tx *store.Tx) error) {
		t.Helper()
		err := st.Update(t.Context(), fn)
		got, isUser := AsUserError(err)
		if !isUser || got != msg {
			t.Errorf("%s: err = %v, want user error %q", name, err, msg)
		}
	}
	wantOK := func(name string, fn func(tx *store.Tx) error) {
		t.Helper()
		if err := st.Update(t.Context(), fn); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	// Chat: the limit covers the whole typed line, prefix included.
	wantOK("chat at limit", func(tx *store.Tx) error {
		return ParseAndSendChat(tx, now, rng, aliceID, strings.Repeat("a", MaxChatLength))
	})
	wantRefused("chat past limit", "Message too long.", func(tx *store.Tx) error {
		return ParseAndSendChat(tx, now, rng, aliceID, strings.Repeat("a", MaxChatLength+1))
	})
	wantRefused("ooc past limit with prefix", "Message too long.", func(tx *store.Tx) error {
		return ParseAndSendChat(tx, now, rng, aliceID, "/ooc "+strings.Repeat("a", MaxChatLength))
	})

	// Writing on a building: refused text costs no AP and is not stored.
	wantRefused("write past limit", "Message too long.", func(tx *store.Tx) error {
		_, err := ExecuteAction(tx, d, now, rng, aliceID, "write", ActionParams{Message: strings.Repeat("w", MaxWritingLength+1)})
		return err
	})
	wantOK("write at limit", func(tx *store.Tx) error {
		_, err := ExecuteAction(tx, d, now, rng, aliceID, "write", ActionParams{Message: strings.Repeat("w", MaxWritingLength)})
		return err
	})
	err = st.View(t.Context(), func(tx *store.Tx) error {
		alice, err := tx.CharacterByID(aliceID)
		if err != nil {
			return err
		}
		if alice.APMilli != 97000 {
			t.Errorf("AP after one refused and one accepted write = %d, want 97000", alice.APMilli)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("View: %v", err)
	}

	// Bio.
	bioAt := strings.Repeat("b", MaxBioLength)
	bioOver := bioAt + "b"
	wantOK("bio at limit", func(tx *store.Tx) error {
		return UpdateProfile(tx, d, aliceID, UpdateProfileRequest{Bio: &bioAt})
	})
	wantRefused("bio past limit", "Bio too long.", func(tx *store.Tx) error {
		return UpdateProfile(tx, d, aliceID, UpdateProfileRequest{Bio: &bioOver})
	})

	// Settlement description.
	wantOK("description at limit", func(tx *store.Tx) error {
		return UpdateSettlementProfile(tx, settlementID, UpdateSettlementProfileRequest{
			Name: "Oakvale", Description: strings.Repeat("d", MaxSettlementDescriptionLength),
		})
	})
	wantRefused("description past limit", "Description too long.", func(tx *store.Tx) error {
		return UpdateSettlementProfile(tx, settlementID, UpdateSettlementProfileRequest{
			Name: "Oakvale", Description: strings.Repeat("d", MaxSettlementDescriptionLength+1),
		})
	})
}
