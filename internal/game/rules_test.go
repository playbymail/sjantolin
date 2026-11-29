// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"math"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

func loadTestData(t *testing.T) *data.Data {
	t.Helper()
	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	return d
}

func TestWeightAndEncumbrance(t *testing.T) {
	d := loadTestData(t)

	items := []store.ItemStack{
		{ItemID: "ocarina", Count: 1}, // weight 1
		{ItemID: "log", Count: 2},
		{ItemID: "stone", Count: 3},
	}
	got := CalculateWeight(d, items)
	want := d.Items["ocarina"].Weight + 2*d.Items["log"].Weight + 3*d.Items["stone"].Weight
	if got != want {
		t.Errorf("CalculateWeight = %d, want %d", got, want)
	}

	tiers := []struct {
		w    int
		want string
	}{
		{0, "None"},
		{1, "Light"},
		{10, "Light"},
		{11, "Medium"},
		{20, "Medium"},
		{21, "Heavy"},
		{40, "Heavy"},
		{41, "Very Heavy"},
		{50, "Very Heavy"},
		{51, "Encumbered"},
	}
	for _, tc := range tiers {
		if got := MeasureWeight(tc.w); got != tc.want {
			t.Errorf("MeasureWeight(%d) = %q, want %q", tc.w, got, tc.want)
		}
	}
}

func TestIsVisiblePlayer(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	cutoff := ActivePlayerCutoff(now)

	cases := []struct {
		name string
		c    *store.Character
		want bool
	}{
		{"creature", &store.Character{IsCreature: true, HP: 10, LastAction: now}, false},
		{"active dazed", &store.Character{HP: 0, LastAction: now.Add(-time.Hour)}, true},
		{"inactive healthy", &store.Character{HP: 10, LastAction: now.Add(-10 * 24 * time.Hour)}, true},
		{"inactive dazed", &store.Character{HP: 0, LastAction: now.Add(-10 * 24 * time.Hour)}, false},
	}
	for _, tc := range cases {
		if got := IsVisiblePlayer(tc.c, cutoff); got != tc.want {
			t.Errorf("%s: IsVisiblePlayer = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestResolveTileBuildingAndTerrain(t *testing.T) {
	d := loadTestData(t)

	// Exterior field with HP <= 4 resolves to dirt; HP > 4 resolves to _exterior_field.
	b, tr := ResolveTileBuildingAndTerrain(d, &store.Tile{Z: 0, Terrain: "grassland_1", Building: "field", HP: 4})
	if b == nil || b.ID != "field" || tr.ID != "dirt" {
		t.Errorf("unsown field = (%v, %v), want (field, dirt)", b, tr)
	}
	_, tr = ResolveTileBuildingAndTerrain(d, &store.Tile{Z: 0, Terrain: "grassland_1", Building: "field", HP: 10})
	if tr.ID != "_exterior_field" {
		t.Errorf("sown field terrain = %q, want _exterior_field", tr.ID)
	}

	// Interior of cave (z=1) must keep _interior_cave, not _exterior_cave.
	b, tr = ResolveTileBuildingAndTerrain(d, &store.Tile{Z: 1, Terrain: "_interior_cave", Building: "cave"})
	if b == nil || b.ID != "cave" || tr.ID != "_interior_cave" {
		t.Errorf("interior cave = (%v, %v), want (cave, _interior_cave)", b, tr)
	}

	// Exterior of cave (z=0) resolves to _exterior_cave.
	_, tr = ResolveTileBuildingAndTerrain(d, &store.Tile{Z: 0, Terrain: "grassland_1", Building: "cave"})
	if tr.ID != "_exterior_cave" {
		t.Errorf("exterior cave terrain = %q, want _exterior_cave", tr.ID)
	}
}

func TestCalculateRecovery(t *testing.T) {
	d := loadTestData(t)
	alive := &store.Character{HP: 50, SettlementID: 7}
	dazed := &store.Character{HP: 0, SettlementID: 7}

	cases := []struct {
		name      string
		char      *store.Character
		skills    map[string]bool
		tile      *store.Tile
		occupants int
		want      float64
	}{
		{"plain grassland", alive, nil, &store.Tile{Terrain: "grassland_1"}, 1, 3.0},
		{"dazed outdoors", dazed, nil, &store.Tile{Terrain: "grassland_1"}, 1, 1.0},
		{"hotspring bonus", alive, nil, &store.Tile{Terrain: "hotspring"}, 1, 3.5},
		{"marsh bonus", alive, nil, &store.Tile{Terrain: "marsh"}, 1, 3.5},
		{"campfire exterior", alive, nil, &store.Tile{Z: 0, Terrain: "grassland_1", Building: "campfire"}, 1, 3.5},
		{"hut interior ok", alive, nil, &store.Tile{Z: 1, Terrain: "_interior_hut", Building: "hut"}, 2, 3.5},
		{"hut interior overcrowded", alive, nil, &store.Tile{Z: 1, Terrain: "_interior_hut", Building: "hut"}, 3, 3.0},
		{"cottage interior", alive, nil, &store.Tile{Z: 1, Terrain: "_interior_cottage", Building: "cottage"}, 1, 4.0},
		{"hospital same settlement", alive, nil, &store.Tile{Z: 1, Terrain: "_interior_hospital", Building: "hospital", SettlementID: 7}, 1, 3.5},
		{"hospital medicine", alive, map[string]bool{"medicine": true}, &store.Tile{Z: 1, Terrain: "_interior_hospital", Building: "hospital", SettlementID: 7}, 1, 4.0},
		{"hospital dazed", dazed, nil, &store.Tile{Z: 1, Terrain: "_interior_hospital", Building: "hospital", SettlementID: 7}, 1, 2.0},
		{"hospital wrong settlement", alive, nil, &store.Tile{Z: 1, Terrain: "_interior_hospital", Building: "hospital", SettlementID: 9}, 1, 3.0},
		{"wall forces minimum", alive, nil, &store.Tile{Z: 0, Terrain: "grassland_1", Building: "wall"}, 1, 1.0},
		{"guardstand quirk zero bonus", alive, nil, &store.Tile{Z: 1, Terrain: "_interior_guardstand", Building: "guardstand", SettlementID: 7}, 1, 3.0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CalculateRecovery(d, tc.char, tc.skills, tc.tile, tc.occupants)
			if math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("CalculateRecovery = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCostToEnter(t *testing.T) {
	d := loadTestData(t)
	char := &store.Character{SettlementID: 1}
	grass := &store.Tile{X: 0, Y: 0, Terrain: "grassland_1"}

	cases := []struct {
		name     string
		weight   int
		skills   map[string]bool
		from, to *store.Tile
		season   data.Season
		wantCost float64
		wantOK   bool
	}{
		{"grass to grass", 0, nil, grass, &store.Tile{X: 1, Y: 0, Terrain: "grassland_1"}, data.Summer, 1.0, true},
		{"trail to trail", 0, nil, &store.Tile{X: 0, Y: 0, Terrain: "grassland_1", Building: "trail"}, &store.Tile{X: 1, Y: 0, Terrain: "grassland_1", Building: "trail"}, data.Summer, 0.5, true},
		{"encumbered doubles cost", 71, nil, grass, &store.Tile{X: 1, Y: 0, Terrain: "grassland_1"}, data.Summer, 2.0, true},
		{"weight 70 not encumbered", 70, nil, grass, &store.Tile{X: 1, Y: 0, Terrain: "grassland_1"}, data.Summer, 1.0, true},
		{"floodplain spring", 0, nil, grass, &store.Tile{X: 1, Y: 0, Terrain: "floodplain"}, data.Spring, 5.0, true},
		{"floodplain summer", 0, nil, grass, &store.Tile{X: 1, Y: 0, Terrain: "floodplain"}, data.Summer, 2.0, true},
		{"sea deep without swimming", 0, nil, grass, &store.Tile{X: 1, Y: 0, Terrain: "sea_deep"}, data.Summer, 0, false},
		{"sea deep with swimming", 0, map[string]bool{"swimming": true}, grass, &store.Tile{X: 1, Y: 0, Terrain: "sea_deep"}, data.Summer, 4.0, true},
		{"hill climb normal", 0, nil, grass, &store.Tile{X: 1, Y: 0, Terrain: "hill_mid_side"}, data.Summer, 4.0, true},
		{"hill climb mountaineering", 0, map[string]bool{"mountaineering": true}, grass, &store.Tile{X: 1, Y: 0, Terrain: "hill_mid_side"}, data.Summer, 2.0, true},
		{"cliff blocked without mountaineering", 0, nil, grass, &store.Tile{X: 1, Y: 0, Terrain: "cliff_face_low"}, data.Summer, 0, false},
		{"cliff with mountaineering", 0, map[string]bool{"mountaineering": true}, grass, &store.Tile{X: 1, Y: 0, Terrain: "cliff_face_low"}, data.Summer, 8.0, true},
		{"wall from ground", 0, nil, grass, &store.Tile{X: 1, Y: 0, Terrain: "grassland_1", Building: "wall"}, data.Summer, 50.0, true},
		{"wall from wall", 0, nil, &store.Tile{X: 0, Y: 0, Terrain: "grassland_1", Building: "wall"}, &store.Tile{X: 1, Y: 0, Terrain: "grassland_1", Building: "wall"}, data.Summer, 5.0, true},
		{"gate own settlement", 0, nil, grass, &store.Tile{X: 1, Y: 0, Terrain: "grassland_1", Building: "gate", SettlementID: 1}, data.Summer, 5.0, true},
		{"gate foreign settlement", 0, nil, grass, &store.Tile{X: 1, Y: 0, Terrain: "grassland_1", Building: "gate", SettlementID: 2}, data.Summer, 50.0, true},
		{"guardstand enter same xy", 0, nil, &store.Tile{X: 1, Y: 0, Z: 0, Terrain: "grassland_1", Building: "guardstand"}, &store.Tile{X: 1, Y: 0, Z: 1, Terrain: "_interior_guardstand", Building: "guardstand"}, data.Summer, 1.0, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := CostToEnter(d, char, tc.weight, tc.skills, tc.from, tc.to, tc.season)
			if ok != tc.wantOK {
				t.Fatalf("CostToEnter ok = %v, want %v (cost=%v)", ok, tc.wantOK, got)
			}
			if ok && math.Abs(got-tc.wantCost) > 1e-9 {
				t.Errorf("CostToEnter cost = %v, want %v", got, tc.wantCost)
			}
		})
	}
}

func TestEffectiveCraftRecipeAndCanTake(t *testing.T) {
	d := loadTestData(t)

	// Tea in hospital with medicine reduces AP from 10 to 5.
	hospitalTile := &store.Tile{Z: 1, Terrain: "_interior_hospital", Building: "hospital"}
	teaRec := EffectiveCraftRecipe(map[string]bool{"medicine": true, "tea_making": true}, hospitalTile, d.Items["tea"])
	if teaRec.Takes.AP != 5 {
		t.Errorf("tea AP in hospital with medicine = %d, want 5", teaRec.Takes.AP)
	}

	// Carpentry in workshop halves AP (ceil) on tagged recipes like timber.
	workshopTile := &store.Tile{Z: 1, Terrain: "_interior_workshop", Building: "workshop"}
	timber := d.Items["timber"]
	baseAP := timber.Craft.Takes.AP
	timberRec := EffectiveCraftRecipe(map[string]bool{"carpentry": true}, workshopTile, timber)
	wantAP := int(math.Ceil(float64(baseAP) / 2.0))
	if timberRec.Takes.AP != wantAP {
		t.Errorf("timber AP in workshop with carpentry = %d, want %d", timberRec.Takes.AP, wantAP)
	}

	// CanTake hard-blocks missing skill, soft-blocks missing items.
	char := &store.Character{APMilli: 50000}
	craftable, hard := CanTake(d, char, map[string]bool{}, map[string]int{}, hospitalTile, teaRec.Takes)
	if craftable || !hard {
		t.Errorf("missing skill: craftable=%v hard=%v, want false, true", craftable, hard)
	}
	craftable, hard = CanTake(d, char, map[string]bool{"tea_making": true}, map[string]int{"thyme": 1}, hospitalTile, teaRec.Takes)
	if craftable || hard {
		t.Errorf("missing items: craftable=%v hard=%v, want false, false", craftable, hard)
	}
	craftable, hard = CanTake(d, char, map[string]bool{"tea_making": true}, map[string]int{"thyme": 2, "bark": 2}, hospitalTile, teaRec.Takes)
	if !craftable || hard {
		t.Errorf("all met: craftable=%v hard=%v, want true, false", craftable, hard)
	}
}
