// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game_test

import (
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func TestBootstrapAndSlugify(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"Ecce", "ecce"},
		{"Test Settlement", "test-settlement"},
		{"  Oak__Vale--North! ", "oak-vale-north"},
	} {
		if got := game.Slugify(tc.in); got != tc.want {
			t.Errorf("Slugify(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	res1, err := game.Bootstrap(t.Context(), st, d, game.BootstrapOptions{
		Now: now,
	})
	if err != nil {
		t.Fatalf("Bootstrap 1: %v", err)
	}
	if res1.TilesLoaded != 4466 || !res1.AdminCreated || res1.AdminID == 0 {
		t.Fatalf("Bootstrap 1 result = %+v", res1)
	}

	// Second run is idempotent and keeps the existing admin.
	res2, err := game.Bootstrap(t.Context(), st, d, game.BootstrapOptions{
		Now: now.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("Bootstrap 2: %v", err)
	}
	if res2.TilesLoaded != 4466 || res2.AdminCreated || res2.AdminID != res1.AdminID {
		t.Fatalf("Bootstrap 2 result = %+v", res2)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		n, err := tx.CountTiles()
		if err != nil {
			return err
		}
		if n != 4466 {
			t.Errorf("CountTiles = %d, want 4466", n)
		}
		admin, err := tx.CharacterByName("Ecce")
		if err != nil {
			return err
		}
		if !admin.Developer || admin.Email != "ecce@example.com" {
			t.Errorf("unexpected admin: %+v", admin)
		}
		if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte("password")); err != nil {
			t.Errorf("admin password hash check failed: %v", err)
		}
		items, err := tx.CharacterItems(admin.ID)
		if err != nil || len(items) != 1 || items[0].ItemID != "ocarina" || items[0].Count != 1 {
			t.Errorf("admin starting items = %v, %v", items, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("View: %v", err)
	}
}
