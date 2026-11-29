// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func openMemoryWorld(t *testing.T) (*store.Store, *data.Data) {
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

func TestRegisterAndAuthorizeWanderer(t *testing.T) {
	st, d := openMemoryWorld(t)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	rng := game.NewRand(42)

	// Seed one non-spawnable tile (ocean) and one spawnable tile (grassland_1).
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(0, 0, 0, "sea_deep", ""); err != nil {
			return err
		}
		if err := tx.UpsertTile(1, 1, 0, "water_shallow", ""); err != nil {
			return err
		}
		return tx.UpsertTile(5, 7, 0, "grassland_1", "westwood")
	})
	if err != nil {
		t.Fatalf("seed tiles: %v", err)
	}

	var created *store.Character
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		created, err = game.Register(tx, d, rng, now, game.RegisterRequest{
			Username:   "Wanderer_1",
			Email:      "wanderer@example.com",
			Password:   "secret123",
			Password2:  "secret123",
			BcryptCost: bcrypt.MinCost,
		})
		return err
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if created.Name != "Wanderer_1" || created.Slug != "wanderer-1" {
		t.Errorf("got name=%q slug=%q", created.Name, created.Slug)
	}
	if created.X != 5 || created.Y != 7 || created.Z != 0 {
		t.Errorf("spawn = (%d,%d,%d), want (5,7,0)", created.X, created.Y, created.Z)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		items, err := tx.CharacterItems(created.ID)
		if err != nil {
			return err
		}
		if len(items) != 1 || items[0].ItemID != "ocarina" || items[0].Count != 1 {
			t.Errorf("starting items = %+v, want 1x ocarina", items)
		}

		// Authorize succeeds case-insensitively on email.
		authChar, err := game.Authorize(tx, "WANDERER@example.com", "secret123")
		if err != nil || authChar.ID != created.ID {
			t.Errorf("Authorize valid = (%v, %v), want id=%d", authChar, err, created.ID)
		}
		// Wrong password fails.
		if _, err := game.Authorize(tx, "wanderer@example.com", "wrong"); !errors.Is(err, game.ErrBadCredentials) {
			t.Errorf("Authorize wrong pw = %v, want ErrBadCredentials", err)
		}
		// Unknown email fails.
		if _, err := game.Authorize(tx, "nobody@example.com", "secret123"); !errors.Is(err, game.ErrBadCredentials) {
			t.Errorf("Authorize unknown = %v, want ErrBadCredentials", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("View: %v", err)
	}
}

func TestRegisterValidationErrors(t *testing.T) {
	st, d := openMemoryWorld(t)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	rng := game.NewRand(7)

	err := st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(2, 2, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		_, err := game.Register(tx, d, rng, now, game.RegisterRequest{
			Username:   "Existing",
			Email:      "existing@example.com",
			Password:   "pass",
			Password2:  "pass",
			BcryptCost: bcrypt.MinCost,
		})
		return err
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	cases := []struct {
		name string
		req  game.RegisterRequest
		want error
	}{
		{"email taken", game.RegisterRequest{Username: "Fresh", Email: "EXISTING@example.com", Password: "p", Password2: "p"}, game.ErrEmailTaken},
		{"name taken", game.RegisterRequest{Username: "existing", Email: "fresh@example.com", Password: "p", Password2: "p"}, game.ErrNameTaken},
		{"too short name", game.RegisterRequest{Username: "abc", Email: "a@example.com", Password: "p", Password2: "p"}, game.ErrTooShort},
		{"empty password", game.RegisterRequest{Username: "abcd", Email: "a@example.com", Password: "", Password2: ""}, game.ErrTooShort},
		{"too long name", game.RegisterRequest{Username: strings.Repeat("a", 21), Email: "a@example.com", Password: "p", Password2: "p"}, game.ErrTooLong},
		{"too long password", game.RegisterRequest{Username: "abcd", Email: "a@example.com", Password: strings.Repeat("x", 65), Password2: strings.Repeat("x", 65)}, game.ErrTooLong},
		{"invalid name", game.RegisterRequest{Username: "bad name!", Email: "a@example.com", Password: "p", Password2: "p"}, game.ErrInvalidName},
		{"invalid email", game.RegisterRequest{Username: "abcd", Email: "not-an-email", Password: "p", Password2: "p"}, game.ErrInvalidEmail},
		{"password mismatch", game.RegisterRequest{Username: "abcd", Email: "a@example.com", Password: "one", Password2: "two"}, game.ErrPasswordMismatch},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.req.BcryptCost = bcrypt.MinCost
			err := st.Update(t.Context(), func(tx *store.Tx) error {
				_, err := game.Register(tx, d, rng, now, tc.req)
				return err
			})
			if !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestRegisterIntoSettlement(t *testing.T) {
	st, d := openMemoryWorld(t)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	rng := game.NewRand(99)

	var openID, closedID, founderID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		founderID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "founder", Name: "Founder", Email: "founder@example.com", X: 10, Y: 12, Now: now,
		})
		if err != nil {
			return err
		}
		openID, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "oakvale", Name: "Oakvale", X: 10, Y: 12, Region: "westwood", FounderID: founderID, Now: now,
		})
		if err != nil {
			return err
		}
		if err := tx.SetSettlementOpen(openID, true); err != nil {
			return err
		}
		closedID, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "ironhold", Name: "Ironhold", X: 20, Y: 22, Region: "westwood", Now: now,
		})
		return err
	})
	if err != nil {
		t.Fatalf("seed settlements: %v", err)
	}

	// Registering into a closed settlement fails.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		_, err := game.Register(tx, d, rng, now, game.RegisterRequest{
			Username: "Newbie", Email: "newbie@example.com", Password: "pw", Password2: "pw",
			SettlementID: closedID, BcryptCost: bcrypt.MinCost,
		})
		return err
	})
	if !errors.Is(err, game.ErrSettlementClosed) {
		t.Fatalf("closed settlement err = %v, want ErrSettlementClosed", err)
	}

	// Registering into an open settlement spawns at its coords and notifies both joiner & founder.
	var newbie *store.Character
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		newbie, err = game.Register(tx, d, rng, now, game.RegisterRequest{
			Username: "Newbie", Email: "newbie@example.com", Password: "pw", Password2: "pw",
			SettlementID: openID, BcryptCost: bcrypt.MinCost,
		})
		return err
	})
	if err != nil {
		t.Fatalf("Register into open settlement: %v", err)
	}
	if newbie.X != 10 || newbie.Y != 12 || newbie.SettlementID != openID || !newbie.SettlementProvisional {
		t.Errorf("unexpected newbie: %+v", newbie)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		newbieMsgs, err := tx.MessagesForRecipient(newbie.ID, 0, 10)
		if err != nil || len(newbieMsgs) != 1 || newbieMsgs[0].Type != "join" {
			t.Errorf("newbie msgs = %+v, %v", newbieMsgs, err)
		}
		founderMsgs, err := tx.MessagesForRecipient(founderID, 0, 10)
		if err != nil || len(founderMsgs) != 1 || founderMsgs[0].Type != "join_nearby" {
			t.Errorf("founder msgs = %+v, %v", founderMsgs, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("View: %v", err)
	}
}

func TestSelectOpenSettlementFavorsSmaller(t *testing.T) {
	open := []game.OpenSettlement{
		{Settlement: &store.Settlement{ID: 1, Name: "BigTown"}, MemberCount: 20},
		{Settlement: &store.Settlement{ID: 2, Name: "SmallCamp"}, MemberCount: 1},
	}
	rng := game.NewRand(12345)
	counts := map[int]int{}
	for range 1000 {
		chosen := game.SelectOpenSettlement(open, rng)
		counts[chosen.Settlement.ID]++
	}
	if counts[2] <= counts[1]*5 {
		t.Errorf("expected SmallCamp (weight 21) to be chosen far more often than BigTown (weight 2): got %+v", counts)
	}
}
