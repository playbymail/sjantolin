// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package data_test

import (
	"math"
	"testing"

	"github.com/playbymail/sjantolin/internal/data"
)

func TestLoadAndCounts(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	checks := []struct {
		name string
		got  int
		want int
	}{
		{"badges", len(d.Badges), 4},
		{"buildings", len(d.Buildings), 25},
		{"creatures", len(d.Creatures), 15},
		{"items", len(d.Items), 57},
		{"regions", len(d.Regions), 6},
		{"skills", len(d.Skills), 39},
		{"terrains", len(d.Terrains), 58},
		{"skill trees", len(d.SkillTrees), 4},
	}
	for _, tc := range checks {
		if tc.got != tc.want {
			t.Errorf("%s count = %d, want %d", tc.name, tc.got, tc.want)
		}
	}
}

func TestSkillTreeHierarchy(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	wantOrder := []string{"wanderer", "herbalist", "crafter", "warrior"}
	if len(d.SkillTreeOrder) != len(wantOrder) {
		t.Fatalf("tree order = %v, want %v", d.SkillTreeOrder, wantOrder)
	}
	for i, id := range wantOrder {
		if d.SkillTreeOrder[i] != id {
			t.Errorf("tree[%d] = %q, want %q", i, d.SkillTreeOrder[i], id)
		}
	}

	// divine_inspiration -> artisanship -> carpentry -> hafting
	node := d.SkillNodes["divine_inspiration"]
	if node == nil {
		t.Fatal("missing divine_inspiration node")
	}
	wantAncestors := []string{"artisanship", "carpentry", "hafting"}
	if len(node.Ancestors) != len(wantAncestors) {
		t.Fatalf("divine_inspiration ancestors = %d, want %d", len(node.Ancestors), len(wantAncestors))
	}
	for i, want := range wantAncestors {
		if node.Ancestors[i].ID != want {
			t.Errorf("ancestor[%d] = %q, want %q", i, node.Ancestors[i].ID, want)
		}
	}

	// Root skill has no parent or ancestors.
	if p := d.SkillNodes["lumberjack"]; p == nil || p.Parent != nil || len(p.Ancestors) != 0 {
		t.Errorf("lumberjack should be a root skill, got %+v", p)
	}
}

func TestWeaponStatsAndSeasonalOdds(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	axe := d.Items["axe_stone"]
	noSkills := func(string) bool { return false }
	allAxeSkills := func(s string) bool {
		return s == "axe_1" || s == "axe_2" || s == "axe_3" || s == "axe_4"
	}
	if got := axe.Accuracy(noSkills); math.Abs(got-0.60) > 1e-9 {
		t.Errorf("axe_stone base accuracy = %v, want 0.60", got)
	}
	if got := axe.Accuracy(allAxeSkills); math.Abs(got-0.80) > 1e-9 {
		t.Errorf("axe_stone skilled accuracy = %v, want 0.80", got)
	}
	if got := axe.Damage(noSkills); got != 2 {
		t.Errorf("axe_stone base damage = %d, want 2", got)
	}
	if got := axe.Damage(allAxeSkills); got != 4 {
		t.Errorf("axe_stone skilled damage = %d, want 4", got)
	}

	// Huckleberry winter quirk: literal 0.5 instead of odds * 0.5.
	hb := d.Items["huckleberry"]
	if got := hb.ModifySearchOdds(data.Winter, 0.15); math.Abs(got-0.5) > 1e-9 {
		t.Errorf("huckleberry winter odds = %v, want 0.5", got)
	}
	if got := hb.ModifySearchOdds(data.Autumn, 0.15); math.Abs(got-0.225) > 1e-9 {
		t.Errorf("huckleberry autumn odds = %v, want 0.225", got)
	}

	// Tea heal vs revive amounts.
	tea := d.Items["tea"]
	medAndHerb := func(s string) bool { return s == "herb_lore" || s == "medicine" }
	if got := tea.HealAmount(true, true, medAndHerb); got != 50 {
		t.Errorf("tea revive in hospital with herb_lore+medicine = %d, want 50", got)
	}
	if got := tea.HealAmount(false, true, medAndHerb); got != 25 {
		t.Errorf("tea heal in hospital with herb_lore+medicine = %d, want 25", got)
	}
}

func TestEmbeddedMapsValid(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	tiles, err := data.LoadMap("shintolin.tsv")
	if err != nil {
		t.Fatalf("LoadMap(shintolin.tsv): %v", err)
	}
	if len(tiles) != 4466 {
		t.Fatalf("LoadMap(shintolin.tsv) = %d tiles, want 4466", len(tiles))
	}
	for i, tile := range tiles {
		if _, ok := d.Terrains[tile.Terrain]; !ok {
			t.Errorf("shintolin.tsv row %d (%d,%d): unknown terrain %q", i, tile.X, tile.Y, tile.Terrain)
		}
		if tile.Region != "" {
			if _, ok := d.Regions[tile.Region]; !ok {
				t.Errorf("shintolin.tsv row %d (%d,%d): unknown region %q", i, tile.X, tile.Y, tile.Region)
			}
		}
	}
}

func TestEmbeddedContent(t *testing.T) {
	notes, err := data.LoadReleaseNotes()
	if err != nil {
		t.Fatalf("LoadReleaseNotes: %v", err)
	}
	if len(notes) != 84 {
		t.Fatalf("LoadReleaseNotes = %d notes, want 84", len(notes))
	}
	if got := notes[0].Date.Format("2006-01-02"); got != "2017-09-12" {
		t.Errorf("newest release note = %s, want 2017-09-12", got)
	}
	if got := notes[len(notes)-1].Date.Format("2006-01-02"); got != "2009-03-16" {
		t.Errorf("oldest release note = %s, want 2009-03-16", got)
	}
	for i := 1; i < len(notes); i++ {
		if !notes[i-1].Date.After(notes[i].Date) {
			t.Errorf("notes not strictly descending at %d: %s vs %s", i, notes[i-1].Date, notes[i].Date)
		}
	}

	sotg := data.SotG20150717()
	if len(sotg) == 0 {
		t.Error("SotG20150717 is empty")
	}
}
