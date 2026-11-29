// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"strings"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

// TestDevTeleportToCoordsValidatesZ covers issue #5: only z 0 and 1 are
// accepted, and z 1 needs a building with an interior on the exterior tile.
func TestDevTeleportToCoordsValidatesZ(t *testing.T) {
	d := loadTestData(t)
	st := openTestStore(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	var aliceID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		for _, c := range [][2]int{{5, 5}, {6, 6}, {7, 7}} {
			if err := tx.UpsertTile(c[0], c[1], 0, "grassland_1", "westwood"); err != nil {
				return err
			}
		}
		if err := tx.SetTileBuilding(6, 6, 0, "hut", 35, false); err != nil {
			return err
		}
		if err := tx.SetTileBuilding(7, 7, 0, "campfire", 10, false); err != nil {
			return err
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 5, Y: 5, Z: 0, Now: now,
		})
		return err
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	tests := []struct {
		name    string
		x, y, z int
		wantErr string
	}{
		{"z too high", 5, 5, 7, "z must be 0"},
		{"negative z", 5, 5, -1, "z must be 0"},
		{"inside without building", 5, 5, 1, "no building with an interior"},
		{"inside building without interior", 7, 7, 1, "no building with an interior"},
		{"inside unmapped tile", 40, 40, 1, "no building with an interior"},
		{"outside", 7, 7, 0, ""},
		{"inside hut", 6, 6, 1, ""},
	}
	for _, tc := range tests {
		err := st.Update(t.Context(), func(tx *store.Tx) error {
			return DevTeleportToCoords(tx, d, now, aliceID, tc.x, tc.y, tc.z)
		})
		var char *store.Character
		if verr := st.View(t.Context(), func(tx *store.Tx) error {
			var err error
			char, err = tx.CharacterByID(aliceID)
			return err
		}); verr != nil {
			t.Fatalf("%s: load alice: %v", tc.name, verr)
		}
		if tc.wantErr == "" {
			if err != nil {
				t.Errorf("%s: unexpected error %v", tc.name, err)
			} else if char.X != tc.x || char.Y != tc.y || char.Z != tc.z {
				t.Errorf("%s: at %d,%d,%d, want %d,%d,%d", tc.name, char.X, char.Y, char.Z, tc.x, tc.y, tc.z)
			}
			continue
		}
		msg, isUser := AsUserError(err)
		if !isUser || !strings.Contains(msg, tc.wantErr) {
			t.Errorf("%s: error = %v, want user error containing %q", tc.name, err, tc.wantErr)
		}
		if char.X == tc.x && char.Y == tc.y && char.Z == tc.z {
			t.Errorf("%s: character moved to refused coordinates", tc.name)
		}
	}
}
