// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func strPtr(s string) *string { return &s }

func TestValidateHTTPURL(t *testing.T) {
	for _, tc := range []struct {
		in      string
		wantOK  bool
		wantOut string
	}{
		{"", true, ""},
		{"https://example.com/pic.png", true, "https://example.com/pic.png"},
		{"http://example.com/a/b", true, "http://example.com/a/b"},
		{"javascript:alert(1)", false, ""},
		{"data:text/html,<script>", false, ""},
		{"ftp://example.com/file", false, ""},
		{"/relative/path.png", false, ""},
		{"https://example.com:8443/x", true, "https://example.com:8443/x"},
		{"http://127.0.0.1/x", true, "http://127.0.0.1/x"},
		{"http://[::1]:8080/x", true, "http://[::1]:8080/x"},
		{"http://example.com./x", true, "http://example.com./x"},
		{"http://user@example.com/x", true, "http://user@example.com/x"},
		// Issue #7: hosts no real hostname can contain.
		{`http://"`, false, ""},
		{"http://<script>", false, ""},
		{`https://"onerror="alert(1)`, false, ""},
		{"http://a'b", false, ""},
		{"http://%3Cx%3E/", false, ""},
		{"http://a_b.com/", false, ""},
		{"http://-a.com/", false, ""},
		{"http://a..com/", false, ""},
		{"http://example.com:/", false, ""},
		{"http://example.com:99999/", false, ""},
		{"http://example.com:+80/", false, ""},
		{"http://[1.2.3.4]/", false, ""},
		{"http://[::1]x/", false, ""},
	} {
		got, err := ValidateHTTPURL(tc.in)
		if tc.wantOK && err != nil {
			t.Errorf("ValidateHTTPURL(%q) unexpected err: %v", tc.in, err)
		}
		if !tc.wantOK && err == nil {
			t.Errorf("ValidateHTTPURL(%q) expected error, got %q", tc.in, got)
		}
		if tc.wantOK && got != tc.wantOut {
			t.Errorf("ValidateHTTPURL(%q) = %q, want %q", tc.in, got, tc.wantOut)
		}
	}
}

func TestProfileUpdatePreservesUnpostedFields(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.InitSchema(t.Context()); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	var aliceID int
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		aliceID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "alice", Name: "Alice", Email: "alice@example.com", PasswordHash: "old", Now: now,
		})
		if err != nil {
			return err
		}
		return tx.GrantBadge(aliceID, "beta_tester", now)
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Update bio/image/title.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		return UpdateProfile(tx, d, aliceID, UpdateProfileRequest{
			Bio:      strPtr("Brave explorer"),
			ImageURL: strPtr("https://example.com/avatar.png"),
			Title:    strPtr("beta_tester"),
		})
	})
	if err != nil {
		t.Fatalf("UpdateProfile bio: %v", err)
	}

	// Reject unowned badge title.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		return UpdateProfile(tx, d, aliceID, UpdateProfileRequest{
			Title: strPtr("developer"),
		})
	})
	if _, ok := AsUserError(err); !ok {
		t.Fatalf("expected user error for unowned badge, got %v", err)
	}

	// Change email only — must preserve bio/image/title!
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		return UpdateProfile(tx, d, aliceID, UpdateProfileRequest{
			Email: strPtr("alice.new@example.com"),
		})
	})
	if err != nil {
		t.Fatalf("UpdateProfile email: %v", err)
	}

	// Change password only — must hash and preserve other fields.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		return UpdateProfile(tx, d, aliceID, UpdateProfileRequest{
			Password:   strPtr("newsecret"),
			BcryptCost: bcrypt.MinCost,
		})
	})
	if err != nil {
		t.Fatalf("UpdateProfile password: %v", err)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		c, err := tx.CharacterByID(aliceID)
		if err != nil {
			return err
		}
		if c.Bio != "Brave explorer" || c.ImageURL != "https://example.com/avatar.png" || c.Title != "beta_tester" {
			t.Errorf("profile fields overwritten: bio=%q img=%q title=%q", c.Bio, c.ImageURL, c.Title)
		}
		if c.Email != "alice.new@example.com" {
			t.Errorf("email = %q", c.Email)
		}
		if _, err := Authorize(tx, "alice.new@example.com", "newsecret"); err != nil {
			t.Errorf("Authorize after password change: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
}

func TestSettlementGovernanceVotePromoteEvictLeave(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.InitSchema(t.Context()); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	rng := NewRand(42)
	var leaderID, fullID, prov1ID, prov2ID, settID int

	err = st.Update(t.Context(), func(tx *store.Tx) error {
		var err error
		leaderID, err = tx.CreateCharacter(store.NewCharacter{Slug: "lead", Name: "Lead", Email: "l@example.com", PasswordHash: "x", Now: now})
		if err != nil {
			return err
		}
		fullID, err = tx.CreateCharacter(store.NewCharacter{Slug: "full", Name: "Full", Email: "f@example.com", PasswordHash: "x", Now: now})
		if err != nil {
			return err
		}
		prov1ID, err = tx.CreateCharacter(store.NewCharacter{Slug: "prov1", Name: "Prov1", Email: "p1@example.com", PasswordHash: "x", Now: now})
		if err != nil {
			return err
		}
		prov2ID, err = tx.CreateCharacter(store.NewCharacter{Slug: "prov2", Name: "Prov2", Email: "p2@example.com", PasswordHash: "x", Now: now})
		if err != nil {
			return err
		}
		settID, err = tx.CreateSettlement(store.NewSettlement{
			Slug: "oakwood", Name: "Oakwood", X: 0, Y: 0, Region: "westwood", FounderID: leaderID, Now: now,
		})
		if err != nil {
			return err
		}
		if err := tx.JoinSettlement(settID, fullID, false, now); err != nil {
			return err
		}
		if err := tx.JoinSettlement(settID, prov1ID, true, now); err != nil {
			return err
		}
		return tx.JoinSettlement(settID, prov2ID, true, now)
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Full member votes for leader; provisional cannot vote; cannot vote for provisional.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := VoteForMember(tx, now, rng, settID, prov1ID, leaderID); err == nil {
			t.Errorf("expected error when provisional votes")
		}
		if err := VoteForMember(tx, now, rng, settID, fullID, prov1ID); err == nil {
			t.Errorf("expected error when voting for provisional")
		}
		return VoteForMember(tx, now, rng, settID, fullID, leaderID)
	})
	if err != nil {
		t.Fatalf("VoteForMember: %v", err)
	}

	// Promote prov1, evict prov2.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := PromoteMember(tx, now, rng, settID, leaderID, prov1ID); err != nil {
			return err
		}
		return EvictMember(tx, now, rng, settID, leaderID, prov2ID)
	})
	if err != nil {
		t.Fatalf("promote/evict: %v", err)
	}

	// Load settlement view and check votes & membership.
	err = st.View(t.Context(), func(tx *store.Tx) error {
		sv, err := LoadSettlementView(tx, d, now, "oakwood", false)
		if err != nil {
			return err
		}
		if len(sv.Members) != 3 {
			t.Fatalf("members = %d, want 3", len(sv.Members))
		}
		for _, m := range sv.Members {
			if m.CharacterID == leaderID && m.Votes != 2 {
				t.Errorf("leader votes = %d, want 2", m.Votes)
			}
			if m.CharacterID == prov1ID && m.Provisional {
				t.Errorf("prov1 still provisional after PromoteMember")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("LoadSettlementView: %v", err)
	}

	// Leader leaves settlement: leader_id cleared and left_nearby records Leader=true.
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		return LeaveSettlement(tx, now, rng, settID, leaderID)
	})
	if err != nil {
		t.Fatalf("LeaveSettlement: %v", err)
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		s, err := tx.SettlementByID(settID)
		if err != nil {
			return err
		}
		if s.LeaderID != 0 {
			t.Errorf("leaderID = %d, want 0", s.LeaderID)
		}
		msgs, err := tx.MessagesForRecipient(fullID, 0, 5)
		if err != nil {
			return err
		}
		if len(msgs) == 0 || msgs[0].Type != "left_nearby" {
			t.Fatalf("expected left_nearby message, got %+v", msgs)
		}
		p, err := DecodeMessagePayload(msgs[0].PayloadJSON)
		if err != nil {
			return err
		}
		if !p.Leader {
			t.Errorf("left_nearby payload.Leader = false, want true")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify leave: %v", err)
	}
}

func TestMapViewTrackingAndRankingsAll14Metrics(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.InitSchema(t.Context()); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	var p1ID int
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(0, 0, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		if err := tx.UpsertTile(1, 0, 0, "forest_1", "westwood"); err != nil {
			return err
		}
		var err error
		p1ID, err = tx.CreateCharacter(store.NewCharacter{Slug: "tracker", Name: "Tracker", Email: "t@example.com", PasswordHash: "x", X: 0, Y: 0, Now: now})
		if err != nil {
			return err
		}
		if _, err := tx.CreateCharacter(store.NewCharacter{Slug: "other", Name: "Other", Email: "o@example.com", PasswordHash: "x", X: 1, Y: 0, Now: now}); err != nil {
			return err
		}
		if _, err := tx.CreateSettlement(store.NewSettlement{Slug: "haven", Name: "Haven", X: 0, Y: 0, Region: "westwood", FounderID: p1ID, Now: now}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Without tracking: other player and move directions are hidden on 9x9 map.
	err = st.View(t.Context(), func(tx *store.Tx) error {
		mv, err := LoadMapView(tx, d, now, p1ID)
		if err != nil {
			return err
		}
		if mv.HasTracking {
			t.Fatalf("expected HasTracking=false")
		}
		east := mv.Grid[4][5] // center is [4][4], east is [4][5]
		if len(east.People) != 0 || east.Direction != "" {
			t.Errorf("without tracking expected no people/dir on east cell, got people=%d dir=%q", len(east.People), east.Direction)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("LoadMapView without tracking: %v", err)
	}

	// Grant tracking and verify east cell shows 1 person and direction "e".
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		return tx.AddSkill(p1ID, "tracking")
	})
	if err != nil {
		t.Fatalf("AddSkill: %v", err)
	}
	err = st.View(t.Context(), func(tx *store.Tx) error {
		mv, err := LoadMapView(tx, d, now, p1ID)
		if err != nil {
			return err
		}
		east := mv.Grid[4][5]
		if len(east.People) != 1 || east.Direction != "e" {
			t.Errorf("with tracking expected 1 person and dir 'e', got people=%d dir=%q", len(east.People), east.Direction)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("LoadMapView with tracking: %v", err)
	}

	// Verify all 14 ranking metrics work and dev-only metrics reject non-devs.
	err = st.View(t.Context(), func(tx *store.Tx) error {
		if len(RankingSpecs) != 14 {
			t.Fatalf("len(RankingSpecs) = %d, want 14", len(RankingSpecs))
		}
		for _, spec := range RankingSpecs {
			if spec.DeveloperOnly {
				if _, err := LoadRankings(tx, d, now, spec.Key, false); !errors.Is(err, ErrDeveloperOnly) {
					t.Errorf("metric %q non-dev err = %v, want ErrDeveloperOnly", spec.Key, err)
				}
			}
			rv, err := LoadRankings(tx, d, now, spec.Key, true)
			if err != nil {
				t.Errorf("LoadRankings(%q): %v", spec.Key, err)
				continue
			}
			if spec.Key == "bigtowns" {
				if len(rv.Settlements) != 2 || rv.Settlements[1].SyntheticName != "Unsettled" || rv.Settlements[1].ActivePopulation != 1 {
					t.Errorf("bigtowns = %+v, want Haven + Unsettled(1)", rv.Settlements)
				}
			}
		}
		if _, err := LoadRankings(tx, d, now, "nonexistent", true); !errors.Is(err, ErrInvalidMetric) {
			t.Errorf("invalid metric err = %v, want ErrInvalidMetric", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("LoadRankings: %v", err)
	}
}

func TestDevAndManageAndAdminHelpers(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.InitSchema(t.Context()); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	rng := NewRand(7)
	var devID int
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := tx.UpsertTile(0, 0, 0, "grassland_1", "westwood"); err != nil {
			return err
		}
		var err error
		devID, err = tx.CreateCharacter(store.NewCharacter{
			Slug: "ecce", Name: "Ecce", Email: "ecce@example.com", PasswordHash: "x", X: 0, Y: 0, Now: now,
		})
		return err
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	err = st.Update(t.Context(), func(tx *store.Tx) error {
		if err := DevDaze(tx, now, devID); err != nil {
			return err
		}
		if err := DevReplenishHP(tx, now, devID); err != nil {
			return err
		}
		if err := DevReplenishAP(tx, devID); err != nil {
			return err
		}
		if err := DevMaterializeItem(tx, d, devID, "stone", 5); err != nil {
			return err
		}
		if err := DevConstructBuilding(tx, d, devID, "hut"); err != nil {
			return err
		}
		if err := DevDestroyBuilding(tx, d, now, rng, devID); err != nil {
			return err
		}
		if _, err := DevSpawnCreature(tx, d, now, devID, "boar"); err != nil {
			return err
		}
		if err := DevAnnounce(tx, now, rng, "Welcome!"); err != nil {
			return err
		}
		created, err := ManagePaintTile(tx, d, 9, 9, "forest_1", "westwood")
		if err != nil || !created {
			t.Errorf("ManagePaintTile create: created=%v err=%v", created, err)
		}
		created, err = ManagePaintTile(tx, d, 9, 9, "", "")
		if err != nil || created {
			t.Errorf("ManagePaintTile update: created=%v err=%v", created, err)
		}
		if _, err := AdminSetDeveloper(tx, "ecce@example.com", true); err != nil {
			return err
		}
		if _, err := AdminGrantBadge(tx, d, now, "Ecce", "developer"); err != nil {
			return err
		}
		if _, err := AdminSetBanned(tx, "ecce", true); err != nil {
			return err
		}
		if _, err := AdminSetBanned(tx, "ecce", false); err != nil {
			return err
		}
		if _, err := AdminChangePassword(tx, "ecce", "newpw", bcrypt.MinCost); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("ops: %v", err)
	}

	err = st.View(t.Context(), func(tx *store.Tx) error {
		c, err := tx.CharacterByID(devID)
		if err != nil {
			return err
		}
		if !c.Developer || c.Banned || c.HP != 50 || c.APMilli != 100000 {
			t.Errorf("char state unexpected: %+v", c)
		}
		tile, err := tx.TileAt(9, 9, 0)
		if err != nil {
			return err
		}
		if tile.Terrain != "forest_1" || tile.Region != "westwood" {
			t.Errorf("tile (9,9) = %+v", tile)
		}
		msgs, err := tx.MessagesForRecipient(devID, 0, 10)
		if err != nil {
			return err
		}
		foundAnn := false
		for _, m := range msgs {
			if m.Type == "announcement" && m.Text == "Welcome!" {
				foundAnn = true
			}
		}
		if !foundAnn {
			t.Errorf("missing announcement message")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
}

func TestDevMaterializeItemRejectsHugeQuantity(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.InitSchema(t.Context()); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		id, err := tx.CreateCharacter(store.NewCharacter{Slug: "dev", Name: "Dev", Email: "dev@example.com", Now: now})
		if err != nil {
			return err
		}
		if err := DevMaterializeItem(tx, d, id, "log", MaxMaterializeQuantity); err != nil {
			t.Errorf("materialize %d: %v", MaxMaterializeQuantity, err)
		}
		err = DevMaterializeItem(tx, d, id, "log", MaxMaterializeQuantity+1)
		if _, ok := AsUserError(err); !ok {
			t.Errorf("materialize %d: err = %v, want user error", MaxMaterializeQuantity+1, err)
		}
		items, err := tx.CharacterItems(id)
		if err != nil {
			return err
		}
		if len(items) != 1 || items[0].Count != MaxMaterializeQuantity {
			t.Errorf("items = %+v, want one stack of %d", items, MaxMaterializeQuantity)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
