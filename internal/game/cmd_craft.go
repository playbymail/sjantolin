// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// TakeSpec generalizes RecipeTakes with the runtime-only take rules
// (tile_items, tile_hp, membership, seasons) used by actions such as
// take_building, chop, build, and farming.
//
// Coffee: commands/take/*.coffee
type TakeSpec struct {
	AP         int
	Developer  bool
	Settlement bool
	Membership bool
	Buildings  []string
	Skill      string
	Seasons    []data.Season
	TerrainTag string
	Tools      []string
	Items      map[string]int
	TileItems  map[string]int
	TileHP     int
}

// GiveSpec generalizes RecipeGives with runtime-only give rules (favor, terrain).
//
// Coffee: commands/give/*.coffee
type GiveSpec struct {
	Items   map[string]int
	XP      map[string]int
	TileHP  int
	Favor   int
	Terrain string
}

// CraftRecipe pairs an optional validation hook with TakeSpec and GiveSpec.
//
// Coffee: commands/craft.coffee
type CraftRecipe struct {
	Validate func() error
	Takes    TakeSpec
	Gives    GiveSpec
}

// CraftResult reports any broken tools after ExecuteRecipe succeeds.
type CraftResult struct {
	BrokenItems []string
}

func takeSpecFromRecipe(r data.RecipeTakes) TakeSpec {
	return TakeSpec{
		AP:         r.AP,
		Developer:  r.Developer,
		Settlement: r.Settlement,
		Buildings:  r.Buildings,
		Skill:      r.Skill,
		TerrainTag: r.TerrainTag,
		Tools:      r.Tools,
		Items:      r.Items,
	}
}

func giveSpecFromRecipe(g data.RecipeGives) GiveSpec {
	return GiveSpec{
		Items:  g.Items,
		XP:     g.XP,
		TileHP: g.TileHP,
	}
}

// Take validates every requirement in takes, applies all deductions, and rolls
// tool breakage, removing any broken tools from char's inventory.
//
// Coffee: commands/take.coffee
// Coffee: commands/take/ap.coffee
// Coffee: commands/take/building.coffee
// Coffee: commands/take/developer.coffee
// Coffee: commands/take/items.coffee
// Coffee: commands/take/membership.coffee
// Coffee: commands/take/season.coffee
// Coffee: commands/take/settlement.coffee
// Coffee: commands/take/skill.coffee
// Coffee: commands/take/terrain_tag.coffee
// Coffee: commands/take/tile_hp.coffee
// Coffee: commands/take/tile_items.coffee
// Coffee: commands/take/tools.coffee
func Take(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, char *store.Character, tile *store.Tile, takes TakeSpec) ([]string, error) {
	skills, err := loadSkillSet(tx, char.ID)
	if err != nil {
		return nil, err
	}
	inv, _, err := loadItemMap(tx, char.ID)
	if err != nil {
		return nil, err
	}
	var tileInv map[string]int
	if len(takes.TileItems) > 0 && tile != nil {
		stacks, err := tx.TileItems(tile.X, tile.Y, tile.Z)
		if err != nil {
			return nil, err
		}
		tileInv = make(map[string]int, len(stacks))
		for _, st := range stacks {
			tileInv[st.ItemID] = st.Count
		}
	}

	// --- CAN phase ---
	if takes.Developer && !char.Developer {
		return nil, userError("Developers Only")
	}
	if takes.Skill != "" && !skills[takes.Skill] {
		return nil, userErrorf("You must have the skill %s to do that.", takes.Skill)
	}
	if takes.AP < 0 {
		return nil, userError("Invalid AP Quantity")
	}
	if takes.AP > 0 && char.APMilli < takes.AP*1000 {
		return nil, userError("Insufficient AP")
	}
	if len(takes.Buildings) > 0 {
		if tile == nil || !slices.Contains(takes.Buildings, tile.Building) {
			return nil, userError("You cannot do that here.")
		}
	}
	if takes.Settlement && (tile == nil || tile.SettlementID == 0) {
		return nil, userError("You must do this within a settlement.")
	}
	if takes.Membership && tile != nil && tile.SettlementID != 0 {
		if char.SettlementID != tile.SettlementID || char.SettlementProvisional {
			return nil, userError("You must belong to this settlement to do that.")
		}
	}
	if len(takes.Seasons) > 0 {
		cur := Calendar(now).Season
		if !slices.Contains(takes.Seasons, cur) {
			names := make([]string, len(takes.Seasons))
			for i, s := range takes.Seasons {
				names[i] = strings.ToLower(string(s))
			}
			return nil, userErrorf("You must wait until %s before you can do that.", strings.Join(names, " or "))
		}
	}
	if takes.TerrainTag != "" {
		if tile == nil {
			return nil, userError("You cannot do that on this kind of terrain.")
		}
		tr := d.Terrains[tile.Terrain]
		if tr == nil || !tr.HasTag(takes.TerrainTag) {
			return nil, userError("You cannot do that on this kind of terrain.")
		}
	}
	for _, toolID := range takes.Tools {
		if inv[toolID] <= 0 {
			name := toolID
			if it := d.Items[toolID]; it != nil {
				name = it.Name
			}
			return nil, userErrorf("You must have a %s to do that.", name)
		}
	}
	for _, itemID := range sortedMapKeys(takes.Items) {
		needed := takes.Items[itemID]
		if inv[itemID] < needed {
			plural := itemID
			if it := d.Items[itemID]; it != nil {
				if it.Plural != "" {
					plural = it.Plural
				} else {
					plural = it.Name
				}
			}
			return nil, userErrorf("You don't have enough %s to do that.", plural)
		}
	}
	if len(takes.TileItems) > 0 {
		ref := "The area"
		if tile != nil && tile.Building != "" {
			if b := d.Buildings[tile.Building]; b != nil {
				ref = "The " + b.Name
			}
		}
		for _, itemID := range sortedMapKeys(takes.TileItems) {
			needed := takes.TileItems[itemID]
			if tileInv[itemID] < needed {
				plural := itemID
				if it := d.Items[itemID]; it != nil {
					if it.Plural != "" {
						plural = it.Plural
					} else {
						plural = it.Name
					}
				}
				return nil, userErrorf("%s doesn't have enough %s to do that.", ref, plural)
			}
		}
	}

	// --- TAKE phase ---
	if takes.AP > 0 {
		if err := ChargeAP(tx, char, float64(takes.AP), now); err != nil {
			return nil, err
		}
	}
	for _, itemID := range sortedMapKeys(takes.Items) {
		if err := tx.RemoveCharacterItem(char.ID, itemID, takes.Items[itemID]); err != nil {
			return nil, err
		}
	}
	for _, itemID := range sortedMapKeys(takes.TileItems) {
		if err := tx.RemoveTileItem(tile.X, tile.Y, tile.Z, itemID, takes.TileItems[itemID]); err != nil {
			return nil, err
		}
	}
	if takes.TileHP > 0 && tile != nil {
		maxHP := tile.HP
		if b := d.Buildings[tile.Building]; b != nil && b.MaxHP() > maxHP {
			maxHP = b.MaxHP()
		}
		if err := tx.UpdateTileHP(tile.X, tile.Y, tile.Z, -takes.TileHP, maxHP); err != nil {
			return nil, err
		}
		tile.HP -= takes.TileHP
		if tile.HP < 0 {
			tile.HP = 0
		}
	}

	// --- BROKEN TOOLS phase ---
	broken := CalculateBroken(d, takes.Tools, rng)
	for _, toolID := range broken {
		if err := tx.RemoveCharacterItem(char.ID, toolID, 1); err != nil {
			return nil, err
		}
	}
	return broken, nil
}

// Give applies all outputs in gives to char and/or tile.
//
// Coffee: commands/give/favor.coffee
// Coffee: commands/give/items.coffee
// Coffee: commands/give/terrain.coffee
// Coffee: commands/give/tile_hp.coffee
// Coffee: commands/give/xp.coffee
func Give(tx *store.Tx, d *data.Data, char *store.Character, tile *store.Tile, gives GiveSpec) error {
	for _, itemID := range sortedMapKeys(gives.Items) {
		qty := gives.Items[itemID]
		if qty <= 0 {
			continue
		}
		if d.Items[itemID] == nil {
			return userError("Invalid Item")
		}
		if char != nil {
			if err := tx.AddCharacterItem(char.ID, itemID, qty); err != nil {
				return err
			}
		} else if tile != nil {
			if _, err := tx.EnsureTile(tile.X, tile.Y, tile.Z, defaultTerrainForZ(tile.Z)); err != nil {
				return err
			}
			if err := tx.AddTileItem(tile.X, tile.Y, tile.Z, itemID, qty); err != nil {
				return err
			}
		}
	}
	if char != nil {
		for _, cat := range sortedMapKeys(gives.XP) {
			delta := gives.XP[cat]
			if delta == 0 {
				continue
			}
			if err := tx.GiveXP(char.ID, cat, delta); err != nil {
				return err
			}
		}
	}
	if gives.TileHP > 0 && tile != nil && tile.Building != "" {
		if b := d.Buildings[tile.Building]; b != nil {
			maxHP := b.MaxHP()
			if err := tx.UpdateTileHP(tile.X, tile.Y, tile.Z, gives.TileHP, maxHP); err != nil {
				return err
			}
			tile.HP += gives.TileHP
			if tile.HP > maxHP {
				tile.HP = maxHP
			}
		}
	}
	if gives.Favor != 0 {
		if tile == nil || tile.SettlementID == 0 {
			return userError("No settlement to grant favor to!")
		}
		if err := tx.AddSettlementFavor(tile.SettlementID, gives.Favor); err != nil {
			return err
		}
	}
	if gives.Terrain != "" && tile != nil && gives.Terrain != tile.Terrain {
		if _, err := tx.EnsureTile(tile.X, tile.Y, tile.Z, defaultTerrainForZ(tile.Z)); err != nil {
			return err
		}
		if err := tx.SetTileTerrain(tile.X, tile.Y, tile.Z, gives.Terrain); err != nil {
			return err
		}
		tile.Terrain = gives.Terrain
	}
	return nil
}

// ExecuteRecipe runs validate -> take -> give for a recipe, returning any broken tools.
//
// Coffee: commands/craft.coffee
func ExecuteRecipe(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, char *store.Character, tile *store.Tile, recipe CraftRecipe) (*CraftResult, error) {
	if recipe.Validate != nil {
		if err := recipe.Validate(); err != nil {
			return nil, fmt.Errorf("%w", err)
		}
	}
	broken, err := Take(tx, d, now, rng, char, tile, recipe.Takes)
	if err != nil {
		return nil, err
	}
	if err := Give(tx, d, char, tile, recipe.Gives); err != nil {
		return nil, err
	}
	return &CraftResult{BrokenItems: broken}, nil
}
