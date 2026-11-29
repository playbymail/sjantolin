// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"maps"
	"math"
	"slices"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

const (
	// MaxDisplayWeight is the encumbrance display bar maximum in apps/game/routes/game.coffee.
	MaxDisplayWeight = 50
	// MaxMoveWeight is the encumbrance threshold that doubles movement AP in queries/cost_to_enter.coffee.
	MaxMoveWeight = 70
	// MinimumRecovery is the floor for hourly AP recovery in queries/calculate_recovery.coffee.
	MinimumRecovery = 1.0
	// FieldStartingHP is the threshold separating an unsown field from a growing field.
	FieldStartingHP = 4
)

// CalculateWeight returns the total carried weight of items.
//
// Coffee: queries/calculate_weight.coffee
func CalculateWeight(d *data.Data, items []store.ItemStack) int {
	weight := 0
	for _, stack := range items {
		if it := d.Items[stack.ItemID]; it != nil {
			weight += it.Weight * stack.Count
		}
	}
	return weight
}

// MeasureWeight returns the encumbrance tier label shown on the game HUD.
//
// Coffee: apps/game/routes/game.coffee
func MeasureWeight(weight int) string {
	switch {
	case weight == 0:
		return "None"
	case weight <= 10:
		return "Light"
	case weight <= 20:
		return "Medium"
	case weight <= 40:
		return "Heavy"
	case weight <= MaxDisplayWeight:
		return "Very Heavy"
	default:
		return "Encumbered"
	}
}

// CalculateHungerDebuff returns the AP recovery debuff from hunger.
// Preserved as 0 matching queries/calculate_hunger_debuff.coffee.
//
// Coffee: queries/calculate_hunger_debuff.coffee
func CalculateHungerDebuff(_ *store.Character, _ *store.Tile) float64 {
	return 0
}

// IsVisiblePlayer reports whether c is a non-creature player who either acted
// after cutoff (last 5 days) or has HP > 0.
//
// Coffee: queries/active_or_healthy_players.coffee
func IsVisiblePlayer(c *store.Character, cutoff time.Time) bool {
	if c == nil || c.IsCreature {
		return false
	}
	return c.LastAction.After(cutoff) || c.HP > 0
}

// buildingExteriorTerrain returns the exterior terrain ID for a building on tile,
// or "" if the building does not override the tile's terrain.
func buildingExteriorTerrain(b *data.Building, tile *store.Tile) string {
	if b == nil {
		return ""
	}
	if b.IsField {
		if tile != nil && tile.HP <= FieldStartingHP {
			return "dirt"
		}
		return "_exterior_field"
	}
	return b.Exterior
}

// ResolveTileBuildingAndTerrain resolves the building and display terrain for
// tile on the game view. Exterior overrides apply only on z=0 tiles.
//
// Coffee: apps/game/routes/game.coffee
func ResolveTileBuildingAndTerrain(d *data.Data, tile *store.Tile) (*data.Building, *data.Terrain) {
	defTerrain := d.Terrains[data.DefaultTerrain]
	if tile == nil {
		return nil, defTerrain
	}
	var building *data.Building
	if tile.Building != "" {
		building = d.Buildings[tile.Building]
	}
	terrainID := tile.Terrain
	if tile.Z == 0 && building != nil {
		if ext := buildingExteriorTerrain(building, tile); ext != "" {
			terrainID = ext
		}
	}
	if terrainID == "" {
		terrainID = data.DefaultTerrain
	}
	terrain := d.Terrains[terrainID]
	if terrain == nil {
		terrain = defTerrain
	}
	return building, terrain
}

// GetBuildingAndTerrain resolves a tile's building and terrain for movement
// cost calculations.
//
// Coffee: queries/get_building_and_terrain.coffee
func GetBuildingAndTerrain(d *data.Data, tile *store.Tile) (*data.Building, *data.Terrain) {
	defTerrain := d.Terrains[data.DefaultTerrain]
	if tile == nil {
		return nil, defTerrain
	}
	var building *data.Building
	if tile.Building != "" {
		building = d.Buildings[tile.Building]
	}
	var terrain *data.Terrain
	if building != nil {
		if ext := buildingExteriorTerrain(building, tile); ext != "" {
			terrain = d.Terrains[ext]
		}
	}
	if terrain == nil && tile.Terrain != "" {
		terrain = d.Terrains[tile.Terrain]
	}
	if terrain == nil {
		terrain = defTerrain
	}
	return building, terrain
}

// CalculateRecovery computes a character's hourly AP recovery rate on tile,
// given the number of visible (active or healthy) player occupants on tile.
//
// Coffee: queries/calculate_recovery.coffee
func CalculateRecovery(d *data.Data, char *store.Character, skills map[string]bool, tile *store.Tile, occupantCount int) float64 {
	recovery := data.APPerHour
	if char.HP <= 0 {
		recovery = MinimumRecovery
	}

	// Terrain bonus (always reads tile.Terrain directly, not exterior override).
	var terrain *data.Terrain
	if tile != nil && tile.Terrain != "" {
		terrain = d.Terrains[tile.Terrain]
	} else {
		terrain = d.Terrains[data.DefaultTerrain]
	}
	if terrain != nil {
		recovery += terrain.Recovery
	}

	// Building bonus.
	if tile != nil && tile.Building != "" {
		if b := d.Buildings[tile.Building]; b != nil && b.Recovery.Present {
			if b.MaxOccupancy == 0 || occupantCount <= b.MaxOccupancy {
				recovery += buildingRecoveryBonus(b, char, skills, tile, occupantCount)
			}
		}
	}

	if recovery < MinimumRecovery {
		recovery = MinimumRecovery
	}
	return recovery
}

func buildingRecoveryBonus(b *data.Building, char *store.Character, skills map[string]bool, tile *store.Tile, occupantCount int) float64 {
	spec := b.Recovery
	if spec.ForceMinimum {
		return -100000000
	}
	// Preserve guardstand.coffee undefined MAX_OCCUPANCY quirk (PORTING.md section 7).
	if spec.BrokenZeroOccupancy {
		return 0
	}
	if spec.RequireAlive && char.HP <= 0 {
		return 0
	}
	if spec.RequireInterior && tile.Z == 0 {
		return 0
	}
	if spec.CheckOccupancy && b.MaxOccupancy > 0 && occupantCount > b.MaxOccupancy {
		return 0
	}
	if spec.RequireSameSettlement && tile.SettlementID != char.SettlementID {
		return 0
	}
	if char.HP <= 0 && spec.DazedAmount != 0 {
		return spec.DazedAmount
	}
	if spec.MedicineAmount != 0 && skills["medicine"] {
		return spec.MedicineAmount
	}
	return spec.Amount
}

func isWallConnectBuilding(id string) bool {
	return id == "wall" || id == "gate" || id == "guardstand"
}

// CostToEnter calculates the AP cost to move from fromTile to toTile.
// Returns (cost, true) if passable, or (0, false) if movement is blocked.
//
// Coffee: queries/cost_to_enter.coffee
func CostToEnter(d *data.Data, char *store.Character, weight int, skills map[string]bool, fromTile, toTile *store.Tile, season data.Season) (float64, bool) {
	_, fromTerrain := GetBuildingAndTerrain(d, fromTile)
	toBuilding, toTerrain := GetBuildingAndTerrain(d, toTile)

	apCost := 1.0

	// Terrain cost_to_exit (only cliff_face_* implements cost_to_exit).
	if fromTerrain != nil && fromTerrain.Cost.Kind == data.TerrainCostCliff {
		toAlt := 0
		if toTerrain != nil {
			toAlt = toTerrain.Altitude
		}
		if toAlt >= fromTerrain.Altitude {
			// 0 extra
		} else if skills["mountaineering"] {
			apCost += 7
		} else {
			return 0, false
		}
	}

	// Terrain cost_to_enter.
	if toTerrain != nil {
		extra, ok := terrainEnterExtra(toTerrain, fromTerrain, skills, season)
		if !ok {
			return 0, false
		}
		apCost += extra
	}

	// Building cost_to_enter.
	if toBuilding != nil {
		apCost += buildingEnterExtra(toBuilding, char, fromTile, toTile)
	}

	if apCost < 0.5 {
		apCost = 0.5
	}
	if weight > MaxMoveWeight {
		apCost *= 2
	}
	return apCost, true
}

func terrainEnterExtra(to, from *data.Terrain, skills map[string]bool, season data.Season) (float64, bool) {
	spec := to.Cost
	switch spec.Kind {
	case data.TerrainCostDefault:
		return 0, true
	case data.TerrainCostFixed:
		return spec.FixedCost, true
	case data.TerrainCostSkill:
		if skills[spec.CostSkill] {
			return spec.SkillCost, true
		}
		if spec.ImpassableWithoutSkill {
			return 0, false
		}
		return spec.NormalCost, true
	case data.TerrainCostFloodplain:
		if season == data.Spring {
			return 4, true
		}
		return 1, true
	case data.TerrainCostHill:
		fromAlt := 0
		if from != nil {
			fromAlt = from.Altitude
		}
		if fromAlt >= to.Altitude {
			return 0, true
		}
		if skills["mountaineering"] {
			return 1, true
		}
		return float64((to.Altitude-fromAlt)*2 - 1), true
	case data.TerrainCostCliff:
		fromAlt := 0
		if from != nil {
			fromAlt = from.Altitude
		}
		if fromAlt >= to.Altitude {
			return 0, true
		}
		if skills["mountaineering"] {
			return 7, true
		}
		return 0, false
	default:
		return 0, true
	}
}

func buildingEnterExtra(to *data.Building, char *store.Character, fromTile, toTile *store.Tile) float64 {
	switch to.EnterCost {
	case data.BuildingEnterCostFixedOne:
		return 1
	case data.BuildingEnterCostTrail:
		if fromTile != nil && fromTile.Building == "trail" {
			return -0.5
		}
		return 0
	case data.BuildingEnterCostWall:
		if fromTile != nil && isWallConnectBuilding(fromTile.Building) {
			return 4
		}
		return 49
	case data.BuildingEnterCostGate:
		if toTile != nil && char.SettlementID == toTile.SettlementID {
			return 4
		}
		if fromTile != nil && isWallConnectBuilding(fromTile.Building) {
			return 4
		}
		return 49
	case data.BuildingEnterCostGuardstand:
		if fromTile != nil && toTile != nil && fromTile.X == toTile.X && fromTile.Y == toTile.Y {
			return 0
		}
		return 4
	default:
		return 0
	}
}

// EffectiveCraftRecipe returns a copy of item.Craft with hospital+medicine and
// workshop+carpentry AP reductions applied.
//
// Coffee: data/actions/craft.coffee, data/skills/carpentry.coffee
func EffectiveCraftRecipe(skills map[string]bool, tile *store.Tile, item *data.Item) data.Recipe {
	if item == nil || item.Craft == nil {
		return data.Recipe{}
	}
	rec := *item.Craft
	if item.Craft.Takes.Items != nil {
		rec.Takes.Items = maps.Clone(item.Craft.Takes.Items)
	}
	if item.Craft.Takes.Tools != nil {
		rec.Takes.Tools = slices.Clone(item.Craft.Takes.Tools)
	}
	if item.Craft.Takes.Buildings != nil {
		rec.Takes.Buildings = slices.Clone(item.Craft.Takes.Buildings)
	}
	if item.Craft.Takes.Tags != nil {
		rec.Takes.Tags = slices.Clone(item.Craft.Takes.Tags)
	}
	if item.Craft.Gives.Items != nil {
		rec.Gives.Items = maps.Clone(item.Craft.Gives.Items)
	}
	if item.Craft.Gives.XP != nil {
		rec.Gives.XP = maps.Clone(item.Craft.Gives.XP)
	}

	if item.HospitalMedicineAPReduction > 0 && skills["medicine"] && tile != nil && tile.Z != 0 && tile.Building == "hospital" {
		rec.Takes.AP -= item.HospitalMedicineAPReduction
	}
	if skills["carpentry"] && tile != nil && tile.Z != 0 && tile.Building == "workshop" && rec.Takes.AP >= 2 {
		if slices.Contains(rec.Takes.Tags, "carpentry:ap-reduction") {
			rec.Takes.AP = int(math.Ceil(float64(rec.Takes.AP) / 2.0))
		}
	}
	return rec
}

// CanTake evaluates recipe requirements against character and tile state.
// hardBlocked is true when a hard prerequisite (developer or skill) fails,
// meaning the recipe should be hidden from action dropdowns.
//
// Coffee: queries/can_take.coffee, commands/take/*.coffee
func CanTake(d *data.Data, char *store.Character, skills map[string]bool, inv map[string]int, tile *store.Tile, takes data.RecipeTakes) (craftable bool, hardBlocked bool) {
	// Hard requirements checked first (developer, skill).
	if takes.Developer && !char.Developer {
		return false, true
	}
	if takes.Skill != "" && !skills[takes.Skill] {
		return false, true
	}

	// Soft requirements (recipe shown with ❌ if unmet).
	if takes.AP > 0 && char.AP() < float64(takes.AP) {
		return false, false
	}
	if len(takes.Buildings) > 0 {
		if tile == nil || !slices.Contains(takes.Buildings, tile.Building) {
			return false, false
		}
	}
	if takes.Settlement && (tile == nil || tile.SettlementID == 0) {
		return false, false
	}
	if takes.TerrainTag != "" {
		if tile == nil {
			return false, false
		}
		t := d.Terrains[tile.Terrain]
		if t == nil || !t.HasTag(takes.TerrainTag) {
			return false, false
		}
	}
	for _, toolID := range takes.Tools {
		if inv[toolID] <= 0 {
			return false, false
		}
	}
	for itemID, needed := range takes.Items {
		if inv[itemID] < needed {
			return false, false
		}
	}
	return true, false
}

// CalculateTileActions returns the deduplicated terrain and building action keys
// available on tile for the current season.
//
// Coffee: queries/calculate_actions.coffee, data/buildings/field.coffee
func CalculateTileActions(d *data.Data, tile *store.Tile, season data.Season) []string {
	if tile == nil {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	add := func(keys []string) {
		for _, k := range keys {
			if k != "" && !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}

	if t := d.Terrains[tile.Terrain]; t != nil {
		add(t.Actions)
	}
	if tile.Building != "" {
		if b := d.Buildings[tile.Building]; b != nil {
			if b.IsField {
				switch season {
				case data.Spring, data.Summer:
					if tile.HP <= FieldStartingHP {
						add([]string{"field_sow"})
					} else {
						add([]string{"field_water"})
					}
				case data.Autumn:
					add([]string{"field_harvest"})
				}
			} else {
				add(b.Actions)
			}
		}
	}
	return out
}
