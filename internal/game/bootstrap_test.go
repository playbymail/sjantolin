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
	res1, err := game.Bootstrap(t.Context(), st, d, testAdmin(now))
	if err != nil {
		t.Fatalf("Bootstrap 1: %v", err)
	}
	if res1.TilesLoaded != 4466 || !res1.AdminCreated || res1.AdminID == 0 {
		t.Fatalf("Bootstrap 1 result = %+v", res1)
	}

	// Second run is idempotent and keeps the existing admin.
	res2, err := game.Bootstrap(t.Context(), st, d, testAdmin(now.Add(time.Hour)))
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
		admin, err := tx.CharacterByName("Founder")
		if err != nil {
			return err
		}
		if !admin.Developer || admin.Email != "founder@example.com" {
			t.Errorf("unexpected admin: %+v", admin)
		}
		if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte("correct horse battery")); err != nil {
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

// testAdmin returns bootstrap options for a valid admin account.
func testAdmin(now time.Time) game.BootstrapOptions {
	return game.BootstrapOptions{
		AdminName:     "Founder",
		AdminEmail:    "founder@example.com",
		AdminPassword: "correct horse battery",
		BcryptCost:    bcrypt.MinCost,
		Now:           now,
	}
}

// TestBootstrapRequiresAdminAccount checks that Bootstrap has no default admin
// account and rejects invalid ones before writing anything.
func TestBootstrapRequiresAdminAccount(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		modify func(*game.BootstrapOptions)
		want   error
	}{
		{"no name", func(o *game.BootstrapOptions) { o.AdminName = "" }, game.ErrBootstrapNameRequired},
		{"short name", func(o *game.BootstrapOptions) { o.AdminName = "Abc" }, game.ErrBootstrapInvalidName},
		{"long name", func(o *game.BootstrapOptions) { o.AdminName = "A23456789012345678901" }, game.ErrBootstrapInvalidName},
		{"bad name", func(o *game.BootstrapOptions) { o.AdminName = "Bad Name" }, game.ErrBootstrapInvalidName},
		{"no email", func(o *game.BootstrapOptions) { o.AdminEmail = "" }, game.ErrBootstrapInvalidEmail},
		{"bad email", func(o *game.BootstrapOptions) { o.AdminEmail = "founder" }, game.ErrBootstrapInvalidEmail},
		{"no password", func(o *game.BootstrapOptions) { o.AdminPassword = "" }, game.ErrBootstrapPasswordRequired},
		{"long password", func(o *game.BootstrapOptions) {
			o.AdminPassword = strings.Repeat("x", game.MaxPasswordLength+1)
		}, game.ErrBootstrapPasswordTooLong},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, err := store.Open(store.Memory)
			if err != nil {
				t.Fatalf("store.Open: %v", err)
			}
			defer func() { _ = st.Close() }()
			opts := testAdmin(now)
			tc.modify(&opts)
			if _, err := game.Bootstrap(t.Context(), st, d, opts); !errors.Is(err, tc.want) {
				t.Errorf("Bootstrap err = %v, want %v", err, tc.want)
			}
		})
	}
}

// TestBootstrapHashesAtDefaultCost checks that a zero BcryptCost hashes the
// admin password at bcrypt.DefaultCost rather than the weakest cost.
func TestBootstrapHashesAtDefaultCost(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	opts := testAdmin(time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	opts.BcryptCost = 0
	res, err := game.Bootstrap(t.Context(), st, d, opts)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		admin, err := tx.CharacterByID(res.AdminID)
		if err != nil {
			return err
		}
		cost, err := bcrypt.Cost([]byte(admin.PasswordHash))
		if err != nil {
			return err
		}
		if cost != bcrypt.DefaultCost {
			t.Errorf("admin bcrypt cost = %d, want %d", cost, bcrypt.DefaultCost)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("View: %v", err)
	}
}
