// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

func TestPhase7StoreQueries(t *testing.T) {
	st := openTestStore(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	cutoff := now.Add(-5 * 24 * time.Hour)
	oldTime := now.Add(-10 * 24 * time.Hour)

	var aliceID, bobID, carolID, s1ID, s2ID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", PasswordHash: "h1", Now: oldTime,
		})
		if err != nil {
			return err
		}
		bobID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "bob", Name: "Bob", Email: "bob@example.com", PasswordHash: "h2", Now: now.Add(-2 * time.Hour),
		})
		if err != nil {
			return err
		}
		carolID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "carol", Name: "Carol", Email: "carol@example.com", PasswordHash: "h3", Now: now.Add(-1 * time.Hour),
		})
		if err != nil {
			return err
		}

		if err := tx.ChangeAP(aliceID, -1000, 0, 100000, &now); err != nil {
			return err
		}
		if err := tx.AddCharacterKillsAndFrags(aliceID, 5, 10); err != nil {
			return err
		}
		if err := tx.IncrementCharacterRevives(aliceID); err != nil {
			return err
		}
		if err := tx.UpdateCharacterHP(bobID, 50, 0, oldTime); err != nil {
			return err
		}
		if err := tx.ChangeAP(bobID, 0, 0, 100000, &oldTime); err != nil {
			return err
		}

		s1ID, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "alpha", Name: "Alpha", X: 1, Y: 1, Region: "westwood", FounderID: aliceID, Now: oldTime,
		})
		if err != nil {
			return err
		}
		if err := tx.AddSettlementFavor(s1ID, 42); err != nil {
			return err
		}
		s2ID, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "beta", Name: "Beta", X: 20, Y: 20, Region: "westwood", FounderID: bobID, Now: now,
		})
		if err != nil {
			return err
		}

		if _, err := tx.InsertMessage(store.ChatMessage{
			Tx: "tx1", Type: "social", SenderID: aliceID, SenderName: "Alice", SenderSlug: "alice",
			RecipientID: aliceID, Volume: "settlement", Text: "hello town", Sent: now.Add(-10 * time.Minute),
			PayloadJSON: `{"settlement_id":1}`,
		}); err != nil {
			return err
		}
		if _, err := tx.InsertMessage(store.ChatMessage{
			Tx: "tx1", Type: "social", SenderID: aliceID, SenderName: "Alice", SenderSlug: "alice",
			RecipientID: bobID, Volume: "settlement", Text: "hello town", Sent: now.Add(-10 * time.Minute),
			PayloadJSON: `{"settlement_id":1}`,
		}); err != nil {
			return err
		}
		if _, err := tx.InsertMessage(store.ChatMessage{
			Tx: "tx2", Type: "social", SenderID: carolID, SenderName: "Carol", SenderSlug: "carol",
			RecipientID: carolID, Volume: "say", Text: "hi nearby", Sent: now,
		}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpdateCharacterEmail(aliceID, "BOB@example.com"); !errors.Is(err, store.ErrEmailTaken) {
			t.Errorf("duplicate email err = %v, want ErrEmailTaken", err)
		}
		return tx.UpdateCharacterEmail(aliceID, "alice2@example.com")
	})
	if err != nil {
		t.Fatalf("UpdateCharacterEmail: %v", err)
	}

	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpdateSettlementProfile(s1ID, store.SettlementProfileUpdate{Name: "beta"}); !errors.Is(err, store.ErrNameTaken) {
			t.Errorf("duplicate settlement name err = %v, want ErrNameTaken", err)
		}
		return tx.UpdateSettlementProfile(s1ID, store.SettlementProfileUpdate{
			Name: "Alpha Prime", Motto: "Onward", Open: true,
		})
	})
	if err != nil {
		t.Fatalf("UpdateSettlementProfile: %v", err)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		uninc, err := tx.CountActiveUnincorporatedPlayers(cutoff)
		if err != nil {
			return err
		}
		if uninc != 1 {
			t.Errorf("unincorporated = %d, want 1", uninc)
		}

		active, err := tx.RankActivePlayers(cutoff)
		if err != nil {
			return err
		}
		if len(active) != 2 {
			t.Errorf("active = %d, want 2", len(active))
		}

		inactive, err := tx.RankInactivePlayers(cutoff)
		if err != nil {
			return err
		}
		if len(inactive) != 1 || inactive[0].ID != bobID {
			t.Errorf("inactive = %+v, want only bob", inactive)
		}

		alive, err := tx.RankAlivePlayers()
		if err != nil {
			return err
		}
		if len(alive) != 2 {
			t.Errorf("alive = %d, want 2", len(alive))
		}

		frags, err := tx.RankFragsPlayers(cutoff, 10)
		if err != nil {
			return err
		}
		if len(frags) < 1 || frags[0].ID != aliceID {
			t.Errorf("frags[0] = %+v, want alice", frags)
		}

		kills, err := tx.RankKillsPlayers(cutoff, 10)
		if err != nil {
			return err
		}
		if len(kills) != 1 || kills[0].ID != aliceID {
			t.Errorf("kills = %+v, want only alice", kills)
		}

		revives, err := tx.RankRevivesPlayers(cutoff, 10)
		if err != nil {
			return err
		}
		if len(revives) != 1 || revives[0].ID != aliceID {
			t.Errorf("revives = %+v, want only alice", revives)
		}

		favor, err := tx.RankFavorSettlements(10)
		if err != nil {
			return err
		}
		if len(favor) != 1 || favor[0].ID != s1ID {
			t.Errorf("favor = %+v, want s1", favor)
		}

		oldtowns, err := tx.RankOldestSettlements(10)
		if err != nil {
			return err
		}
		if len(oldtowns) != 2 || oldtowns[0].ID != s1ID || oldtowns[1].ID != s2ID {
			t.Errorf("oldtowns = %+v", oldtowns)
		}

		newtowns, err := tx.RankNewestSettlements(10)
		if err != nil {
			return err
		}
		if len(newtowns) != 2 || newtowns[0].ID != s2ID {
			t.Errorf("newtowns = %+v", newtowns)
		}

		schat, err := tx.SettlementChatMessages(s1ID, 0, 10)
		if err != nil {
			return err
		}
		if len(schat) != 1 || schat[0].Text != "hello town" {
			t.Errorf("settlement chat = %+v, want 1 deduplicated message", schat)
		}

		allchat, err := tx.AllSocialChatGroups(0, 50)
		if err != nil {
			return err
		}
		if len(allchat) != 2 || allchat[0].Tx != "tx2" || allchat[1].Tx != "tx1" || allchat[1].Recipients != 2 {
			t.Errorf("allchat = %+v", allchat)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("view: %v", err)
	}

	err = st.Update(t.Context(), func(tx *store.Tx) error {
		return tx.RemovePlayer(aliceID)
	})
	if err != nil {
		t.Fatalf("RemovePlayer: %v", err)
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		if _, err := tx.CharacterByID(aliceID); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("alice still exists: %v", err)
		}
		s1, err := tx.SettlementByID(s1ID)
		if err != nil {
			return err
		}
		if s1.LeaderID != 0 {
			t.Errorf("s1.LeaderID = %d, want 0 after leader removal", s1.LeaderID)
		}
		schat, err := tx.SettlementChatMessages(s1ID, 0, 10)
		if err != nil {
			return err
		}
		if len(schat) != 0 {
			t.Errorf("alice's chat messages not deleted: %+v", schat)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify RemovePlayer: %v", err)
	}
}
