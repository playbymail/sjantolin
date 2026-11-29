// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

// TestExecuteActionAdmit checks that ActionParams.Admit runs only after the
// availability, daze, and AP checks pass, and that its error refuses the
// action without charging AP (issue #3).
func TestExecuteActionAdmit(t *testing.T) {
	d := loadTestData(t)
	st := openTestStore(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	rng := NewRand(1)

	var aliceID int
	err := st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(10, 10, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", X: 10, Y: 10, Z: 0, Now: now,
		})
		return err
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	run := func(key string, hp, apMilli int, admitErr error) (calls int, apAfter int, err error) {
		t.Helper()
		uerr := st.Update(t.Context(), func(tx *store.Tx) error {
			if err := tx.SetCharacterHP(aliceID, hp, nil); err != nil {
				return err
			}
			if err := tx.SetCharacterAP(aliceID, apMilli); err != nil {
				return err
			}
			_, err = ExecuteAction(tx, d, now, rng, aliceID, key, ActionParams{
				Admit: func() error { calls++; return admitErr },
			})
			c, cerr := tx.CharacterByID(aliceID)
			if cerr != nil {
				return cerr
			}
			apAfter = c.APMilli
			return nil
		})
		if uerr != nil {
			t.Fatalf("%s: %v", key, uerr)
		}
		return calls, apAfter, err
	}

	refused := &UserError{Msg: "refused"}
	tests := []struct {
		name      string
		key       string
		hp, ap    int
		admitErr  error
		wantCalls int
		wantErr   string
	}{
		{"unknown action", "fly", 50, 100_000, nil, 0, "Invalid Action"},
		{"unavailable action", "attack_building", 50, 100_000, nil, 0, "Invalid Action"},
		{"dazed", "search", 0, 100_000, nil, 0, "You cannot do that while dazed."},
		{"no AP", "search", 50, 0, nil, 0, "You don't have enough AP."},
		{"admitted", "search", 50, 100_000, nil, 1, ""},
		{"admit refuses", "search", 50, 100_000, refused, 1, "refused"},
	}
	for _, tc := range tests {
		calls, apAfter, err := run(tc.key, tc.hp, tc.ap, tc.admitErr)
		if calls != tc.wantCalls {
			t.Errorf("%s: Admit calls = %d, want %d", tc.name, calls, tc.wantCalls)
		}
		msg, _ := AsUserError(err)
		if tc.wantErr == "" && err != nil {
			t.Errorf("%s: unexpected error %v", tc.name, err)
		} else if tc.wantErr != "" && msg != tc.wantErr {
			t.Errorf("%s: error = %v, want %q", tc.name, err, tc.wantErr)
		}
		if tc.name == "admit refuses" && apAfter != tc.ap {
			t.Errorf("%s: AP = %d, want unchanged %d", tc.name, apAfter, tc.ap)
		}
	}
}
