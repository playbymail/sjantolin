// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

// sessionFixture creates a developer (dev), a player (alice), and these sessions:
//
//	dev-own      dev logged in as themself (developer)
//	dev-possess  dev possessing alice (developer)
//	alice-1      alice logged in
//	alice-2      alice logged in on a second browser
func sessionFixture(t *testing.T, st *store.Store, now time.Time) (devID, aliceID int) {
	t.Helper()
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		devID, err = tx.CreateCharacter(store.NewCharacter{Slug: "dev", Name: "Dev", Email: "dev@example.com", Now: now})
		if err != nil {
			return err
		}
		aliceID, err = tx.CreateCharacter(store.NewCharacter{Slug: "alice", Name: "Alice", Email: "alice@example.com", Now: now})
		if err != nil {
			return err
		}
		for _, s := range []store.Session{
			{TokenHash: "dev-own", CharacterID: devID, Developer: true},
			{TokenHash: "dev-possess", CharacterID: aliceID, PossessorID: devID, Developer: true},
			{TokenHash: "alice-1", CharacterID: aliceID},
			{TokenHash: "alice-2", CharacterID: aliceID},
		} {
			s.Created, s.Expires = now, now.Add(time.Hour)
			if err := tx.CreateSession(s); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	return devID, aliceID
}

// loadSessions returns the live sessions by token hash; deleted ones are absent.
func loadSessions(t *testing.T, st *store.Store, now time.Time) map[string]*store.Session {
	t.Helper()
	got := map[string]*store.Session{}
	err := st.View(t.Context(), func(tx *store.Tx) error {
		for _, h := range []string{"dev-own", "dev-possess", "alice-1", "alice-2"} {
			s, err := tx.SessionByTokenHash(h, now)
			if errors.Is(err, store.ErrNotFound) {
				continue
			} else if err != nil {
				return err
			}
			got[h] = s
		}
		return nil
	})
	if err != nil {
		t.Fatalf("load sessions: %v", err)
	}
	return got
}

func TestSetSessionsDeveloper(t *testing.T) {
	st := openTestStore(t)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	devID, aliceID := sessionFixture(t, st, now)

	// Revoking clears the flag and returns the possessing session to the dev.
	if err := st.Update(t.Context(), func(tx *store.Tx) error {
		return tx.SetSessionsDeveloper(devID, false)
	}); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	got := loadSessions(t, st, now)
	if len(got) != 4 {
		t.Fatalf("revoke deleted sessions: have %d, want 4", len(got))
	}
	for _, h := range []string{"dev-own", "dev-possess"} {
		s := got[h]
		if s.Developer || s.CharacterID != devID || s.PossessorID != 0 {
			t.Errorf("%s after revoke = {char %d, possessor %d, dev %v}, want {char %d, possessor 0, dev false}",
				h, s.CharacterID, s.PossessorID, s.Developer, devID)
		}
	}
	if s := got["alice-1"]; s.Developer || s.CharacterID != aliceID {
		t.Errorf("alice-1 changed by revoking dev: %+v", s)
	}

	// Granting sets the flag on the player's own sessions only.
	if err := st.Update(t.Context(), func(tx *store.Tx) error {
		return tx.SetSessionsDeveloper(aliceID, true)
	}); err != nil {
		t.Fatalf("grant: %v", err)
	}
	got = loadSessions(t, st, now)
	if !got["alice-1"].Developer || !got["alice-2"].Developer {
		t.Errorf("grant did not reach alice's sessions: alice-1 %v, alice-2 %v", got["alice-1"].Developer, got["alice-2"].Developer)
	}
	if got["dev-own"].Developer {
		t.Errorf("grant to alice changed dev-own")
	}
}

func TestDeleteCharacterSessions(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	t.Run("all of a player's sessions, but not a dev possessing them", func(t *testing.T) {
		st := openTestStore(t)
		_, aliceID := sessionFixture(t, st, now)
		if err := st.Update(t.Context(), func(tx *store.Tx) error {
			return tx.DeleteCharacterSessions(aliceID, "")
		}); err != nil {
			t.Fatal(err)
		}
		got := loadSessions(t, st, now)
		if got["alice-1"] != nil || got["alice-2"] != nil {
			t.Errorf("alice sessions survived: %v", got)
		}
		if got["dev-own"] == nil || got["dev-possess"] == nil {
			t.Errorf("dev sessions deleted: %v", got)
		}
	})

	t.Run("keeps the excepted session", func(t *testing.T) {
		st := openTestStore(t)
		_, aliceID := sessionFixture(t, st, now)
		if err := st.Update(t.Context(), func(tx *store.Tx) error {
			return tx.DeleteCharacterSessions(aliceID, "alice-1")
		}); err != nil {
			t.Fatal(err)
		}
		got := loadSessions(t, st, now)
		if got["alice-1"] == nil || got["alice-2"] != nil {
			t.Errorf("want only alice-1 kept: have alice-1 %v, alice-2 %v", got["alice-1"] != nil, got["alice-2"] != nil)
		}
	})

	t.Run("includes a dev's possessing session", func(t *testing.T) {
		st := openTestStore(t)
		devID, _ := sessionFixture(t, st, now)
		if err := st.Update(t.Context(), func(tx *store.Tx) error {
			return tx.DeleteCharacterSessions(devID, "")
		}); err != nil {
			t.Fatal(err)
		}
		got := loadSessions(t, st, now)
		if got["dev-own"] != nil || got["dev-possess"] != nil {
			t.Errorf("dev sessions survived: %v", got)
		}
		if len(got) != 2 {
			t.Errorf("have %d sessions, want alice's 2", len(got))
		}
	})
}
