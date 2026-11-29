// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package data

import (
	"fmt"
	"slices"
)

var validSizes = map[string]bool{
	"tiny":  true,
	"small": true,
	"large": true,
}

var validXPCategories = map[string]bool{
	"crafter":   true,
	"herbalist": true,
	"wanderer":  true,
	"warrior":   true,
}

// Load builds and validates the complete static game data catalog.
// The returned Data must be treated as read-only.
func Load() (*Data, error) {
	d := &Data{
		Badges:    buildBadges(),
		Buildings: buildBuildings(),
		Creatures: buildCreatures(),
		Items:     buildItems(),
		Regions:   buildRegions(),
		Skills:    buildSkills(),
		Terrains:  buildTerrains(),
	}

	d.BadgeIDs = sortedKeys(d.Badges)
	d.BuildingIDs = sortedKeys(d.Buildings)
	d.CreatureIDs = sortedKeys(d.Creatures)
	d.ItemIDs = sortedKeys(d.Items)
	d.RegionIDs = sortedKeys(d.Regions)
	d.SkillIDs = sortedKeys(d.Skills)
	d.TerrainIDs = sortedKeys(d.Terrains)

	trees, order, nodes, err := parseSkillTree(skillTreeText, d.Skills)
	if err != nil {
		return nil, err
	}
	d.SkillTrees = trees
	d.SkillTreeOrder = order
	d.SkillNodes = nodes

	if err := d.Validate(); err != nil {
		return nil, err
	}
	return d, nil
}

// Validate checks every cross-reference across the static game data.
// Coffee: test/recipes.coffee
func (d *Data) Validate() error {
	if _, ok := d.Terrains[DefaultTerrain]; !ok {
		return fmt.Errorf("default terrain %q not found", DefaultTerrain)
	}
	for _, si := range StartingItems {
		if _, ok := d.Items[si.Item]; !ok {
			return fmt.Errorf("starting item %q not found", si.Item)
		}
		if si.Count <= 0 {
			return fmt.Errorf("starting item %q has non-positive count %d", si.Item, si.Count)
		}
	}

	// Every defined skill must be placed in the skill tree.
	for _, id := range d.SkillIDs {
		if _, ok := d.SkillNodes[id]; !ok {
			return fmt.Errorf("skill %q is missing from skill_tree.txt", id)
		}
	}

	// Regions -> Creatures.
	for _, id := range d.RegionIDs {
		r := d.Regions[id]
		if r.ID != id {
			return fmt.Errorf("region %q has mismatched ID %q", id, r.ID)
		}
		for creatureID, weight := range r.Spawn {
			if _, ok := d.Creatures[creatureID]; !ok {
				return fmt.Errorf("region %q spawns unknown creature %q", id, creatureID)
			}
			if weight <= 0 {
				return fmt.Errorf("region %q spawn %q has non-positive weight %v", id, creatureID, weight)
			}
		}
	}

	// Creatures -> Items.
	for _, id := range d.CreatureIDs {
		c := d.Creatures[id]
		if c.ID != id {
			return fmt.Errorf("creature %q has mismatched ID %q", id, c.ID)
		}
		if c.HP <= 0 {
			return fmt.Errorf("creature %q has non-positive hp %d", id, c.HP)
		}
		for itemID, qty := range c.Loot {
			if _, ok := d.Items[itemID]; !ok {
				return fmt.Errorf("creature %q loot references unknown item %q", id, itemID)
			}
			if qty <= 0 {
				return fmt.Errorf("creature %q loot %q has non-positive count %d", id, itemID, qty)
			}
		}
		for itemID, qty := range c.ButcherLoot {
			if _, ok := d.Items[itemID]; !ok {
				return fmt.Errorf("creature %q butcher loot references unknown item %q", id, itemID)
			}
			if qty <= 0 {
				return fmt.Errorf("creature %q butcher loot %q has non-positive count %d", id, itemID, qty)
			}
		}
	}

	// Items -> Skills, Buildings, Items.
	for _, id := range d.ItemIDs {
		it := d.Items[id]
		if it.ID != id {
			return fmt.Errorf("item %q has mismatched ID %q", id, it.ID)
		}
		for _, b := range it.AccuracyBonuses {
			if _, ok := d.Skills[b.Skill]; !ok {
				return fmt.Errorf("item %q accuracy bonus references unknown skill %q", id, b.Skill)
			}
		}
		for _, b := range it.DamageBonuses {
			if _, ok := d.Skills[b.Skill]; !ok {
				return fmt.Errorf("item %q damage bonus references unknown skill %q", id, b.Skill)
			}
		}
		if it.WaterFieldGives != "" {
			if _, ok := d.Items[it.WaterFieldGives]; !ok {
				return fmt.Errorf("item %q water_field_gives references unknown item %q", id, it.WaterFieldGives)
			}
		}
		if it.Craft != nil {
			if err := d.validateRecipe("item "+id+" craft", it.Craft); err != nil {
				return err
			}
		}
	}

	// Buildings -> Terrains, Buildings, Skills, Items.
	for _, id := range d.BuildingIDs {
		b := d.Buildings[id]
		if b.ID != id {
			return fmt.Errorf("building %q has mismatched ID %q", id, b.ID)
		}
		if !validSizes[b.Size] {
			return fmt.Errorf("building %q has unknown size %q", id, b.Size)
		}
		if b.Exterior != "" {
			if _, ok := d.Terrains[b.Exterior]; !ok {
				return fmt.Errorf("building %q exterior references unknown terrain %q", id, b.Exterior)
			}
		}
		if b.Interior != "" {
			if _, ok := d.Terrains[b.Interior]; !ok {
				return fmt.Errorf("building %q interior references unknown terrain %q", id, b.Interior)
			}
		}
		for _, up := range b.UpgradeableTo {
			if _, ok := d.Buildings[up]; !ok {
				return fmt.Errorf("building %q upgradeable_to references unknown building %q", id, up)
			}
		}
		for itemID, spec := range b.Sacrifice {
			if _, ok := d.Items[itemID]; !ok {
				return fmt.Errorf("building %q sacrifice references unknown item %q", id, itemID)
			}
			if spec.Count <= 0 || spec.Favor <= 0 {
				return fmt.Errorf("building %q sacrifice %q has invalid spec %+v", id, itemID, spec)
			}
		}
		if b.Build != nil {
			if err := d.validateRecipe("building "+id+" build", b.Build); err != nil {
				return err
			}
		}
		if b.Repair != nil {
			if err := d.validateRecipe("building "+id+" repair", b.Repair); err != nil {
				return err
			}
		}
	}

	// Terrains -> Items, Terrains, Skills.
	for _, id := range d.TerrainIDs {
		t := d.Terrains[id]
		if t.ID != id {
			return fmt.Errorf("terrain %q has mismatched ID %q", id, t.ID)
		}
		for _, sz := range t.Buildable {
			if !validSizes[sz] {
				return fmt.Errorf("terrain %q buildable has unknown size %q", id, sz)
			}
		}
		if t.Cost.CostSkill != "" {
			if _, ok := d.Skills[t.Cost.CostSkill]; !ok {
				return fmt.Errorf("terrain %q cost references unknown skill %q", id, t.Cost.CostSkill)
			}
		}
		for itemID, odds := range t.SearchOdds {
			if _, ok := d.Items[itemID]; !ok {
				return fmt.Errorf("terrain %q search_odds references unknown item %q", id, itemID)
			}
			if odds <= 0 {
				return fmt.Errorf("terrain %q search_odds %q has non-positive odds %v", id, itemID, odds)
			}
		}
		for itemID, odds := range t.DigOdds {
			if _, ok := d.Items[itemID]; !ok {
				return fmt.Errorf("terrain %q dig_odds references unknown item %q", id, itemID)
			}
			if odds <= 0 {
				return fmt.Errorf("terrain %q dig_odds %q has non-positive odds %v", id, itemID, odds)
			}
		}
		if t.GrowTarget != "" {
			if _, ok := d.Terrains[t.GrowTarget]; !ok {
				return fmt.Errorf("terrain %q grow target references unknown terrain %q", id, t.GrowTarget)
			}
		}
		if t.ShrinkTarget != "" {
			if _, ok := d.Terrains[t.ShrinkTarget]; !ok {
				return fmt.Errorf("terrain %q shrink target references unknown terrain %q", id, t.ShrinkTarget)
			}
		}
	}

	return nil
}

func (d *Data) validateRecipe(label string, r *Recipe) error {
	if r.Takes.Skill != "" {
		if _, ok := d.Skills[r.Takes.Skill]; !ok {
			return fmt.Errorf("%s takes unknown skill %q", label, r.Takes.Skill)
		}
	}
	for _, bID := range r.Takes.Buildings {
		if _, ok := d.Buildings[bID]; !ok {
			return fmt.Errorf("%s takes unknown building %q", label, bID)
		}
	}
	for _, toolID := range r.Takes.Tools {
		if _, ok := d.Items[toolID]; !ok {
			return fmt.Errorf("%s takes unknown tool %q", label, toolID)
		}
	}
	for itemID, qty := range r.Takes.Items {
		if _, ok := d.Items[itemID]; !ok {
			return fmt.Errorf("%s takes unknown item %q", label, itemID)
		}
		if qty <= 0 {
			return fmt.Errorf("%s takes non-positive quantity %d of %q", label, qty, itemID)
		}
	}
	for itemID, qty := range r.Gives.Items {
		if _, ok := d.Items[itemID]; !ok {
			return fmt.Errorf("%s gives unknown item %q", label, itemID)
		}
		if qty <= 0 {
			return fmt.Errorf("%s gives non-positive quantity %d of %q", label, qty, itemID)
		}
	}
	for cat, xp := range r.Gives.XP {
		if !validXPCategories[cat] {
			return fmt.Errorf("%s gives unknown xp category %q", label, cat)
		}
		if xp <= 0 {
			return fmt.Errorf("%s gives non-positive xp %d for %q", label, xp, cat)
		}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
