// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// SkillsPageView holds the state needed to render GET /game/skills.
//
// Coffee: apps/game/routes/skills.coffee
type SkillsPageView struct {
	Character           *store.Character
	CharacterSettlement *store.Settlement
	Skills              []string
	SkillSet            map[string]bool
	MaximumSkills       int
}

// LoadSkillsView loads the character's skills, levels, and XP for GET /game/skills.
//
// Coffee: apps/game/routes/skills.coffee
func LoadSkillsView(tx *store.Tx, charID int) (*SkillsPageView, error) {
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return nil, err
	}
	var settlement *store.Settlement
	if char.SettlementID != 0 {
		s, err := tx.SettlementByID(char.SettlementID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		settlement = s
	}
	skills, err := tx.CharacterSkills(char.ID)
	if err != nil {
		return nil, err
	}
	skillSet := make(map[string]bool, len(skills))
	for _, s := range skills {
		skillSet[s] = true
	}
	return &SkillsPageView{
		Character:           char,
		CharacterSettlement: settlement,
		Skills:              skills,
		SkillSet:            skillSet,
		MaximumSkills:       data.MaximumSkills,
	}, nil
}

func findSkillTreeAndNode(d *data.Data, skillID string) (*data.SkillTree, *data.SkillNode) {
	node := d.SkillNodes[skillID]
	if node == nil {
		return nil, nil
	}
	for _, treeID := range d.SkillTreeOrder {
		tree := d.SkillTrees[treeID]
		for _, n := range tree.All {
			if n.ID == skillID {
				return tree, node
			}
		}
	}
	return nil, nil
}

func characterXPForTree(c *store.Character, treeID string) int {
	switch treeID {
	case "wanderer":
		return c.XPWanderer
	case "herbalist":
		return c.XPHerbalist
	case "crafter":
		return c.XPCrafter
	case "warrior":
		return c.XPWarrior
	default:
		return 0
	}
}

// BuySkill purchases skillID for charID if level cap, prerequisites, and XP are met.
//
// Coffee: apps/game/routes/skills.coffee
// Coffee: commands/buy_skill.coffee
func BuySkill(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, charID int, skillID string) error {
	now = now.UTC()
	tree, node := findSkillTreeAndNode(d, skillID)
	if tree == nil || node == nil || node.Skill == nil {
		return userError("Invalid Skill")
	}
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return err
	}
	skills, err := loadSkillSet(tx, char.ID)
	if err != nil {
		return err
	}
	if char.Level >= data.MaximumLevel || len(skills) >= data.MaximumSkills {
		return userError("You have reached the current maximum level; you must unlearn some skills before you can learn any more.")
	}
	if skills[skillID] {
		return userError("You are not able to buy that skill; either you already have it, or lack the required prerequisites.")
	}
	for _, anc := range node.Ancestors {
		if !skills[anc.ID] {
			return userError("You are not able to buy that skill; either you already have it, or lack the required prerequisites.")
		}
	}

	relatedCount := 0
	for _, n := range tree.All {
		if skills[n.ID] {
			relatedCount++
		}
	}
	cost := (2 + relatedCount) * 30
	if characterXPForTree(char, tree.ID) < cost {
		return userErrorf("You do not have sufficient %s xp to buy that skill.", tree.Name)
	}

	if err := tx.AddSkill(char.ID, skillID); err != nil {
		return err
	}
	if err := tx.ApplySkillChange(char.ID, tree.ID, 1, -cost); err != nil {
		return err
	}
	return SendMessage(tx, rng, now, "learned", char, char.ID, "", "", MessagePayload{
		SkillName: node.Skill.Name,
	})
}

// SellSkill unlearns a leaf skill owned by charID (no XP refund).
//
// Coffee: apps/game/routes/skills.coffee
// Coffee: commands/sell_skill.coffee
func SellSkill(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, charID int, skillID string) error {
	now = now.UTC()
	tree, node := findSkillTreeAndNode(d, skillID)
	if tree == nil || node == nil || node.Skill == nil {
		return userError("Invalid Skill")
	}
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return err
	}
	skills, err := loadSkillSet(tx, char.ID)
	if err != nil {
		return err
	}
	if !skills[skillID] {
		return userError("You don't have that skill.")
	}
	for _, child := range node.Children {
		if skills[child.ID] {
			return userErrorf("You cannot sell %s until you have sold all the skills that come after it.", node.Skill.Name)
		}
	}

	if err := tx.RemoveSkill(char.ID, skillID); err != nil {
		return err
	}
	if err := tx.ApplySkillChange(char.ID, tree.ID, -1, 0); err != nil {
		return err
	}
	return SendMessage(tx, rng, now, "unlearned", char, char.ID, "", "", MessagePayload{
		SkillName: node.Skill.Name,
	})
}
