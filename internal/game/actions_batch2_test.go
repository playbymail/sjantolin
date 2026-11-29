// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

func TestChatVolumesAndWriteAction(t *testing.T) {
	d := loadTestData(t)
	st := openTestStore(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	rng := NewRand(99)

	var aliceID, bobID, farID, inactiveID int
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
		// Bob is inside a building 10 tiles away (within shout radius 15).
		bobID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "bob", Name: "Bob", Email: "bob@example.com", X: 20, Y: 10, Z: 1, Now: now,
		})
		if err != nil {
			return err
		}
		// Far is 20 tiles away (outside shout radius 15), active.
		farID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "carol", Name: "Carol", Email: "carol@example.com", X: 30, Y: 10, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		// Inactive player (10 days ago) should not receive OOC.
		inactiveID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "dave", Name: "Dave", Email: "dave@example.com", X: 10, Y: 10, Z: 0, Now: now.Add(-10 * 24 * time.Hour),
		})
		if err != nil {
			return err
		}
		// Alice and Bob share a settlement.
		sid, err := tx.CreateSettlement(store.NewSettlement{
			Slug: "oakvale", Name: "Oakvale", X: 10, Y: 10, Region: "westwood", FounderID: aliceID, Now: now,
		})
		if err != nil {
			return err
		}
		if err := tx.JoinSettlement(sid, bobID, false, now); err != nil {
			return err
		}
		return tx.AddCharacterItem(aliceID, "axe_hand", 1)
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	// Test say, emote, shout, whisper, ooc, settlement.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := ParseAndSendChat(tx, now, rng, aliceID, "hello tile"); err != nil {
			return err
		}
		if err := ParseAndSendChat(tx, now, rng, aliceID, "/me waves"); err != nil {
			return err
		}
		if err := ParseAndSendChat(tx, now, rng, aliceID, "/shout hear me"); err != nil {
			return err
		}
		if err := ParseAndSendChat(tx, now, rng, aliceID, "/w @Carol secret note"); err != nil {
			return err
		}
		if err := ParseAndSendChat(tx, now, rng, aliceID, "/ooc global hello"); err != nil {
			return err
		}
		if err := ParseAndSendChat(tx, now, rng, aliceID, "/g town meeting"); err != nil {
			return err
		}
		_, err := ExecuteAction(tx, d, now, rng, aliceID, "write", ActionParams{Message: "North to Oakvale"})
		return err
	})
	if err != nil {
		t.Fatalf("chat + write: %v", err)
	}

	// Verify settlement error for Carol (unaffiliated) and bad whisper.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := ParseAndSendChat(tx, now, rng, farID, "/g oops"); err == nil {
			t.Fatalf("expected error for unaffiliated /g")
		}
		if err := ParseAndSendChat(tx, now, rng, aliceID, "/w @Nobody hi"); err == nil {
			t.Fatalf("expected error for unknown whisper target")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("error checks: %v", err)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		// Bob (10 tiles away, z=1, same settlement): receives shout, ooc, settlement (3 msgs).
		bobMsgs, err := tx.MessagesForRecipient(bobID, 0, 20)
		if err != nil {
			return err
		}
		if len(bobMsgs) != 3 {
			t.Fatalf("bob msgs = %d, want 3 (shout, ooc, settlement)", len(bobMsgs))
		}
		// Carol (20 tiles away, unaffiliated): receives whisper, ooc (2 msgs).
		carolMsgs, err := tx.MessagesForRecipient(farID, 0, 20)
		if err != nil {
			return err
		}
		if len(carolMsgs) != 2 {
			t.Fatalf("carol msgs = %d, want 2 (whisper, ooc)", len(carolMsgs))
		}
		// Dave (same tile as Alice, inactive): receives say, emote, shout, write_nearby (4 msgs, no ooc).
		daveMsgs, err := tx.MessagesForRecipient(inactiveID, 0, 20)
		if err != nil {
			return err
		}
		if len(daveMsgs) != 4 {
			t.Fatalf("dave msgs = %d, want 4 (say, emote, shout, write_nearby)", len(daveMsgs))
		}
		// Tile writing persisted and Alice spent 3 AP.
		tile, err := tx.TileAt(10, 10, 0)
		if err != nil {
			return err
		}
		if tile.Writing != "North to Oakvale" {
			t.Fatalf("tile writing = %q, want 'North to Oakvale'", tile.Writing)
		}
		alice, err := tx.CharacterByID(aliceID)
		if err != nil {
			return err
		}
		if alice.APMilli != 97000 {
			t.Fatalf("alice AP after write = %d, want 97000", alice.APMilli)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
}
