// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package store_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.InitSchema(t.Context()); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}
	return st
}

func TestOpenMemoryAndIdempotentSchema(t *testing.T) {
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("Open(Memory): %v", err)
	}
	defer func() { _ = st.Close() }()

	// Calling InitSchema twice must succeed.
	for range 2 {
		if err := st.InitSchema(t.Context()); err != nil {
			t.Fatalf("InitSchema: %v", err)
		}
	}

	var count int
	err = st.View(t.Context(), func(tx *store.Tx) error {
		var err error
		count, err = tx.CountTotalPlayers()
		return err
	})
	if err != nil || count != 0 {
		t.Fatalf("CountTotalPlayers = %d, %v; want 0, nil", count, err)
	}
}

func TestCharactersItemsSkillsBadges(t *testing.T) {
	st := openTestStore(t)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	var charID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		charID, err = tx.CreateCharacter(store.NewCharacter{
			Slug:         "ecce",
			Name:         "Ecce",
			Email:        "ecce@example.com",
			PasswordHash: "hashed",
			X:            1,
			Y:            2,
			Z:            0,
			Now:          now,
		})
		if err != nil {
			return err
		}
		// Duplicate name (case-insensitive) fails with ErrNameTaken.
		if _, err := tx.CreateCharacter(store.NewCharacter{
			Slug: "ecce2", Name: "ECCE", Email: "other@example.com", Now: now,
		}); !errors.Is(err, store.ErrNameTaken) {
			t.Errorf("dup name err = %v, want ErrNameTaken", err)
		}
		// Duplicate email fails with ErrEmailTaken.
		if _, err := tx.CreateCharacter(store.NewCharacter{
			Slug: "other", Name: "Other", Email: "ECCE@example.com", Now: now,
		}); !errors.Is(err, store.ErrEmailTaken) {
			t.Errorf("dup email err = %v, want ErrEmailTaken", err)
		}

		// Skills, items, XP, badges, AP.
		if err := tx.AddSkill(charID, "foraging"); err != nil {
			return err
		}
		if err := tx.AddSkill(charID, "foraging"); err != nil { // idempotent
			return err
		}
		if err := tx.AddCharacterItem(charID, "ocarina", 1); err != nil {
			return err
		}
		if err := tx.AddCharacterItem(charID, "stick", 5); err != nil {
			return err
		}
		if err := tx.RemoveCharacterItem(charID, "stick", 2); err != nil {
			return err
		}
		if err := tx.RemoveCharacterItem(charID, "ocarina", 1); err != nil {
			return err
		}
		if err := tx.GiveXP(charID, "crafter", 250); err != nil {
			return err
		}
		if err := tx.GrantBadge(charID, "developer", now); err != nil {
			return err
		}
		later := now.Add(time.Hour)
		if err := tx.ChangeAP(charID, -5500, 0, 100000, &later); err != nil {
			return err
		}
		if err := tx.SetCharacterDeveloper(charID, true); err != nil {
			return err
		}
		// Spawn a creature on the same tile.
		_, err = tx.CreateCreature(store.NewCreature{
			CreatureType: "boar",
			Name:         "wild boar",
			X:            1,
			Y:            2,
			Z:            0,
			HP:           20,
			Now:          now,
		})
		return err
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		c, err := tx.CharacterBySlug("ecce")
		if err != nil {
			return err
		}
		if c.ID != charID || !c.Developer || c.XPCrafter != 250 || c.APMilli != 94500 {
			t.Errorf("unexpected character: %+v", c)
		}
		skills, err := tx.CharacterSkills(charID)
		if err != nil || len(skills) != 1 || skills[0] != "foraging" {
			t.Errorf("skills = %v, %v", skills, err)
		}
		items, err := tx.CharacterItems(charID)
		if err != nil || len(items) != 1 || items[0].ItemID != "stick" || items[0].Count != 3 {
			t.Errorf("items = %v, %v", items, err)
		}
		badges, err := tx.CharacterBadges(charID)
		if err != nil || len(badges) != 1 || badges[0].BadgeID != "developer" {
			t.Errorf("badges = %v, %v", badges, err)
		}
		at, err := tx.CharactersAt(1, 2, 0)
		if err != nil || len(at) != 2 {
			t.Errorf("CharactersAt = %d, %v; want 2", len(at), err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("View: %v", err)
	}
}

func TestTilesSettlementsMessagesSessionsHitsTicks(t *testing.T) {
	st := openTestStore(t)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	err := st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(0, 0, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		if err := tx.SetTileBuilding(0, 0, 0, "totem", 250, true); err != nil {
			return err
		}
		if err := tx.AddTileItem(0, 0, 0, "log", 4); err != nil {
			return err
		}
		if err := tx.RemoveTileItem(0, 0, 0, "log", 1); err != nil {
			return err
		}
		if err := tx.AddTileOveruse(0, 0, 0, 15); err != nil {
			return err
		}
		if err := tx.AddTileOveruse(0, 0, 0, -5); err != nil {
			return err
		}

		founderID, err := tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 0, Y: 0, Now: now,
		})
		if err != nil {
			return err
		}
		memberID, err := tx.CreateCharacter(store.NewCharacter{
			Slug: "bob", Name: "Bob", Email: "bob@example.com", X: 0, Y: 0, Now: now,
		})
		if err != nil {
			return err
		}

		sID, err := tx.CreateSettlement(store.NewSettlement{
			Slug: "oakvale", Name: "Oakvale", X: 0, Y: 0, Region: "westwood", FounderID: founderID, Now: now,
		})
		if err != nil {
			return err
		}
		if err := tx.SetTileSettlement(0, 0, 0, sID); err != nil {
			return err
		}
		if err := tx.JoinSettlement(sID, memberID, true, now); err != nil {
			return err
		}
		if err := tx.PromoteMember(sID, memberID); err != nil {
			return err
		}
		if err := tx.VoteFor(sID, memberID, founderID); err != nil {
			return err
		}
		if err := tx.AddSettlementFavor(sID, 3); err != nil {
			return err
		}

		if _, err := tx.InsertMessage(store.ChatMessage{
			Tx:          "tx1",
			Type:        "social",
			SenderID:    founderID,
			SenderName:  "Alice",
			SenderSlug:  "alice",
			RecipientID: memberID,
			Volume:      "say",
			Text:        "hello",
			Sent:        now,
		}); err != nil {
			return err
		}

		if err := tx.CreateSession(store.Session{
			TokenHash:   "hash1",
			CharacterID: founderID,
			Developer:   true,
			Created:     now,
			Expires:     now.Add(time.Hour),
		}); err != nil {
			return err
		}
		if err := tx.UpdateSessionCharacter("hash1", memberID, founderID); err != nil {
			return err
		}

		if err := tx.RecordHit(founderID, "127.0.0.1", "2026-06-01", now); err != nil {
			return err
		}
		if err := tx.RecordHit(founderID, "127.0.0.1", "2026-06-01", now.Add(time.Minute)); err != nil {
			return err
		}

		return tx.SetTickLastRun("ap", now)
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		tile, err := tx.TileAt(0, 0, 0)
		if err != nil {
			return err
		}
		if tile.Building != "totem" || !tile.HQ || tile.OveruseTenths != 10 {
			t.Errorf("unexpected tile: %+v", tile)
		}
		items, err := tx.TileItems(0, 0, 0)
		if err != nil || len(items) != 1 || items[0].Count != 3 {
			t.Errorf("tile items = %v, %v", items, err)
		}
		s, err := tx.SettlementBySlug("oakvale")
		if err != nil {
			return err
		}
		if s.Favor != 3 {
			t.Errorf("favor = %d, want 3", s.Favor)
		}
		members, err := tx.SettlementMembers(s.ID)
		if err != nil || len(members) != 2 {
			t.Fatalf("members = %v, %v", members, err)
		}
		if members[1].Provisional || members[1].VotingForID != members[0].CharacterID {
			t.Errorf("unexpected second member: %+v", members[1])
		}
		msgs, err := tx.MessagesForRecipient(members[1].CharacterID, 0, 10)
		if err != nil || len(msgs) != 1 || msgs[0].Text != "hello" {
			t.Errorf("msgs = %v, %v", msgs, err)
		}
		sess, err := tx.SessionByTokenHash("hash1", now.Add(10*time.Minute))
		if err != nil {
			return err
		}
		if sess.CharacterID != members[1].CharacterID || sess.PossessorID != members[0].CharacterID {
			t.Errorf("unexpected session: %+v", sess)
		}
		hits, err := tx.HitsByIP("127.0.0.1")
		if err != nil || len(hits) != 1 || hits[0].Hits != 2 {
			t.Errorf("hits = %v, %v", hits, err)
		}
		last, ok, err := tx.TickLastRun("ap")
		if err != nil || !ok || !last.Equal(now) {
			t.Errorf("TickLastRun = %v, %v, %v; want %v, true, nil", last, ok, err, now)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("View: %v", err)
	}
}

func TestActiveCountsYoungunsAndNonDefaultTiles(t *testing.T) {
	st := openTestStore(t)
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	old := now.Add(-10 * 24 * time.Hour)
	cutoff := now.Add(-5 * 24 * time.Hour)

	err := st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(0, 0, 0, "sea_deep", ""); err != nil {
			return err
		}
		if err := tx.UpsertTile(1, 0, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		if err := tx.UpsertTile(2, 0, 0, "forest_1", "westwood"); err != nil {
			return err
		}

		// Active player
		if _, err := tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", Now: now.Add(-time.Hour),
		}); err != nil {
			return err
		}
		// Newest active player
		if _, err := tx.CreateCharacter(store.NewCharacter{
			Slug: "bob", Name: "Bob", Email: "bob@example.com", Now: now,
		}); err != nil {
			return err
		}
		// Banned active player (excluded from CountActivePlayers)
		bannedID, err := tx.CreateCharacter(store.NewCharacter{
			Slug: "cheater", Name: "Cheater", Email: "cheater@example.com", Now: now,
		})
		if err != nil {
			return err
		}
		if err := tx.SetCharacterBanned(bannedID, true); err != nil {
			return err
		}
		// Inactive player (last_action > 5 days ago)
		if _, err := tx.CreateCharacter(store.NewCharacter{
			Slug: "oldtimer", Name: "Oldtimer", Email: "old@example.com", Now: old,
		}); err != nil {
			return err
		}

		sID, err := tx.CreateSettlement(store.NewSettlement{
			Slug: "haven", Name: "Haven", X: 1, Y: 0, Region: "westwood", FounderID: bannedID, Now: now,
		})
		if err != nil {
			return err
		}
		return tx.SetSettlementOpen(sID, true)
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		active, err := tx.CountActivePlayers(cutoff)
		if err != nil || active != 2 {
			t.Errorf("CountActivePlayers = %d, %v; want 2, nil", active, err)
		}
		younguns, err := tx.NewestActivePlayers(cutoff, 2)
		if err != nil || len(younguns) != 2 {
			t.Fatalf("NewestActivePlayers = %d, %v; want 2", len(younguns), err)
		}
		if younguns[0].Slug != "cheater" || younguns[1].Slug != "bob" {
			t.Errorf("younguns order = [%s, %s], want [cheater, bob]", younguns[0].Slug, younguns[1].Slug)
		}
		counts, err := tx.SettlementMemberCounts()
		if err != nil || len(counts) != 1 {
			t.Errorf("SettlementMemberCounts = %+v, %v", counts, err)
		}
		nonDefCount, err := tx.CountNonDefaultTiles("sea_deep")
		if err != nil || nonDefCount != 2 {
			t.Errorf("CountNonDefaultTiles = %d, %v; want 2", nonDefCount, err)
		}
		tile, err := tx.NonDefaultTileAtOffset("sea_deep", 1)
		if err != nil || tile.X != 2 || tile.Terrain != "forest_1" {
			t.Errorf("NonDefaultTileAtOffset(1) = %+v, %v; want (2,0) forest_1", tile, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("View: %v", err)
	}
}

func TestCharactersInRectDazedRevivableAndBroadcastMessages(t *testing.T) {
	st := openTestStore(t)
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)

	var aliceID, bobID, settlementID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 5, Y: 5, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		bobID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "bob", Name: "Bob", Email: "bob@example.com", X: 6, Y: 4, Z: 0, Now: now,
		})
		if err != nil {
			return err
		}
		if _, err := tx.CreateCharacter(store.NewCharacter{
			Slug: "far", Name: "Far", Email: "far@example.com", X: 20, Y: 20, Z: 0, Now: now,
		}); err != nil {
			return err
		}
		if _, err := tx.CreateCreature(store.NewCreature{
			CreatureType: "boar", Name: "Boar", X: 5, Y: 5, Z: 0, HP: 15, Now: now,
		}); err != nil {
			return err
		}
		settlementID, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "oak", Name: "Oak", X: 5, Y: 5, FounderID: aliceID, Now: now,
		})
		if err != nil {
			return err
		}
		if err := tx.JoinSettlement(settlementID, bobID, true, now); err != nil {
			return err
		}
		if err := tx.SetCharacterHP(bobID, 0, &now); err != nil {
			return err
		}
		if err := tx.SetCharacterRevivable(bobID, 20); err != nil {
			return err
		}
		// Global broadcast (RecipientID == 0 -> NULL) + direct message to Alice.
		if _, err := tx.InsertMessage(store.ChatMessage{
			Tx: "tx-bcast", Type: "announcement", Text: "Welcome!", Sent: now,
		}); err != nil {
			return err
		}
		if _, err := tx.InsertMessage(store.ChatMessage{
			Tx: "tx-dir", Type: "social", RecipientID: aliceID, Volume: "say", Text: "Hi", Sent: now.Add(time.Second),
		}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		inRect, err := tx.CharactersInRect(3, 7, 3, 7, 0)
		if err != nil || len(inRect) != 3 {
			t.Fatalf("CharactersInRect = %d, %v; want 3 (alice, bob, boar)", len(inRect), err)
		}
		dazed, err := tx.DazedPlayersInSettlement(settlementID)
		if err != nil || len(dazed) != 1 || dazed[0].ID != bobID {
			t.Fatalf("DazedPlayersInSettlement = %+v, %v; want [bob]", dazed, err)
		}
		if dazed[0].RevivableHP == nil || *dazed[0].RevivableHP != 20 {
			t.Errorf("bob RevivableHP = %v, want 20", dazed[0].RevivableHP)
		}
		msgs, err := tx.MessagesForRecipient(aliceID, 0, 10)
		if err != nil || len(msgs) != 2 {
			t.Fatalf("MessagesForRecipient(alice) = %d, %v; want 2", len(msgs), err)
		}
		if msgs[0].Type != "social" || msgs[1].Type != "announcement" {
			t.Errorf("msgs order = [%s, %s], want [social, announcement]", msgs[0].Type, msgs[1].Type)
		}
		bobMsgs, err := tx.MessagesForRecipient(bobID, 0, 10)
		if err != nil || len(bobMsgs) != 1 || bobMsgs[0].Type != "announcement" {
			t.Errorf("MessagesForRecipient(bob) = %+v, %v; want 1 broadcast", bobMsgs, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("View: %v", err)
	}

	if err := st.Update(t.Context(), func(tx *store.Tx) error {
		return tx.ClearCharacterRevivable(bobID)
	}); err != nil {
		t.Fatalf("ClearCharacterRevivable: %v", err)
	}
	if err := st.View(t.Context(), func(tx *store.Tx) error {
		bob, err := tx.CharacterByID(bobID)
		if err != nil {
			return err
		}
		if bob.RevivableHP != nil {
			t.Errorf("expected nil RevivableHP after clear, got %v", *bob.RevivableHP)
		}
		return nil
	}); err != nil {
		t.Fatalf("View after clear: %v", err)
	}
}

func TestSavepoint(t *testing.T) {
	st := openTestStore(t)
	sentinel := errors.New("undo")
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(0, 0, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		if err := tx.Savepoint(func() error {
			return tx.AddTileItem(0, 0, 0, "log", 2)
		}); err != nil {
			return err
		}
		err := tx.Savepoint(func() error {
			if err := tx.AddTileItem(0, 0, 0, "stone", 5); err != nil {
				return err
			}
			return sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Errorf("Savepoint error = %v, want %v", err, sentinel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.View(t.Context(), func(tx *store.Tx) error {
		items, err := tx.TileItems(0, 0, 0)
		if err != nil {
			return err
		}
		got := map[string]int{}
		for _, it := range items {
			got[it.ItemID] = it.Count
		}
		if got["log"] != 2 || got["stone"] != 0 {
			t.Errorf("tile items = %v, want the released log kept and the rolled-back stone gone", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestBackup(t *testing.T) {
	st := openTestStore(t)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		_, err := tx.CreateCharacter(store.NewCharacter{Slug: "ug", Name: "Ug", Email: "ug@example.com", Now: now})
		return err
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	path := filepath.Join(t.TempDir(), "backup.db")
	if err := st.Backup(t.Context(), path); err != nil {
		t.Fatalf("Backup: %v", err)
	}

	// The copy is a database of its own, with the rows of the original.
	b, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	err = b.View(t.Context(), func(tx *store.Tx) error {
		_, err := tx.CharacterByName("Ug")
		return err
	})
	if err != nil {
		t.Errorf("CharacterByName in the backup: %v", err)
	}

	// A second backup to the same file is refused, and so is a missing directory.
	if err := st.Backup(t.Context(), path); err == nil {
		t.Error("Backup over an existing backup succeeded")
	}
	if err := st.Backup(t.Context(), filepath.Join(t.TempDir(), "missing", "b.db")); err == nil {
		t.Error("Backup into a directory that does not exist succeeded")
	}
}
