// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package data

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed skill_tree.txt
var skillTreeText string

// buildSkills returns all 40 learnable skills.
// Coffee: data/skills/*.coffee
func buildSkills() map[string]*Skill {
	return map[string]*Skill{
		"agriculture": {
			ID:          "agriculture",
			Name:        "Agriculture",
			Description: "Dig fields; plant & tend crops.",
		},
		"artisanship": {
			ID:          "artisanship",
			Name:        "Artisanship",
			Description: "Convert longhouses into workshops.",
		},
		"axe_1": {
			ID:          "axe_1",
			Name:        "Basic Axe",
			Description: "Axes do +1 damage.",
		},
		"axe_2": {
			ID:          "axe_2",
			Name:        "Skilled Axe",
			Description: "Axes hit with +10% accuracy.",
		},
		"axe_3": {
			ID:          "axe_3",
			Name:        "Advanced Axe",
			Description: "Axes do an additional +1 damage.",
		},
		"axe_4": {
			ID:          "axe_4",
			Name:        "Elite Axe",
			Description: "Axes hit with an additional +10% accuracy.",
		},
		"baking": {
			ID:          "baking",
			Name:        "Baking",
			Description: "Bake bread.",
		},
		"butchering": {
			ID:          "butchering",
			Name:        "Butchering",
			Description: "Obtain more meat from slain animals.",
		},
		"carpentry": {
			ID:                      "carpentry",
			Name:                    "Carpentry",
			Description:             "Craft hoes, sickles, spades, stone carpentry tools, and timber; crafting those items costs less AP when in a workshop.",
			WorkshopCarpentryHalfAP: true,
		},
		"carver": {
			ID:          "carver",
			Name:        "Carver",
			Description: "Create ivory axes and ivory spears.",
		},
		"construction": {
			ID:          "construction",
			Name:        "Construction",
			Description: "Build huts and longhouses.",
		},
		"divine_inspiration": {
			ID:          "divine_inspiration",
			Name:        "Divine Inspiration",
			Description: "Build shrines and other religious buildings.",
		},
		"foraging": {
			ID:          "foraging",
			Name:        "Foraging",
			Description: "See the availability of resources when searching; use spades to dig in the ground.",
		},
		"forest_walk": {
			ID:          "forest_walk",
			Name:        "Forest Walk",
			Description: "Reduces the AP cost to move through the forest squares.",
		},
		"hafting": {
			ID:          "hafting",
			Name:        "Hafting",
			Description: "Create stone axes and stone spears.",
		},
		"herb_lore": {
			ID:          "herb_lore",
			Name:        "Herb Lore",
			Description: "Thyme & tea leaves provide better healing.",
		},
		"hospitaller": {
			ID:          "hospitaller",
			Name:        "Hospitaller",
			Description: "Establish new hospitals in longhouse buildings. Halves the cost of reviving yourself from within a hosptial.",
		},
		"lumberjack": {
			ID:          "lumberjack",
			Name:        "Lumberjack",
			Description: "Halves the AP cost to chop down trees.",
		},
		"masonry": {
			ID:          "masonry",
			Name:        "Masonry",
			Description: "Convert workshops into stomemasonries; build stone buildings.",
		},
		"medicine": {
			ID:          "medicine",
			Name:        "Medicine",
			Description: "Heal more efffectively and craft healing items for less AP when inside a hospital. Increase your starting HP when reviving from within a hospital.",
		},
		"milling": {
			ID:          "milling",
			Name:        "Milling",
			Description: "Grind wheat into flour.",
		},
		"mountaineering": {
			ID:          "mountaineering",
			Name:        "Mountaineering",
			Description: "Scale cliffs; reduced AP cost to move through hill and mountain squares.",
		},
		"pottery": {
			ID:          "pottery",
			Name:        "Pottery",
			Description: "Craft clay pots.",
		},
		"quarrying": {
			ID:          "quarrying",
			Name:        "Quarrying",
			Description: "Quarry stones from cliffs.",
		},
		"settling": {
			ID:          "settling",
			Name:        "Settling",
			Description: "Can establish new settlements.",
		},
		"spear_1": {
			ID:          "spear_1",
			Name:        "Basic Spear",
			Description: "Spears do +3 damage.",
		},
		"spear_2": {
			ID:          "spear_2",
			Name:        "Skilled Spear",
			Description: "Spears hit with +25% accuracy.",
		},
		"spear_3": {
			ID:          "spear_3",
			Name:        "Advanced Spear",
			Description: "Spears do an additional +3 damage.",
		},
		"spear_4": {
			ID:          "spear_4",
			Name:        "Elite Spear",
			Description: "Spears hit with an additional +25% accuracy.",
		},
		"stone_working": {
			ID:          "stone_working",
			Name:        "Stone Working",
			Description: "Craft stone blocks, millstones, and masonry tools.",
		},
		"swimming": {
			ID:          "swimming",
			Name:        "Swimming",
			Description: "Reduces the AP cost to move through water squares and can enter deep water.",
		},
		"tea_making": {
			ID:          "tea_making",
			Name:        "Tea Making",
			Description: "Create revitalising herbal teas.",
		},
		"tracking": {
			ID:          "tracking",
			Name:        "Tracking",
			Description: "Animals and people are visible on the large map.",
		},
		"trailblazing": {
			ID:          "trailblazing",
			Name:        "Trailblazing",
			Description: "Build dirt tracks and stockpiles; make signposts.",
		},
		"triage": {
			ID:          "triage",
			Name:        "Triage",
			Description: "See the health level of injured people and creatures.",
		},
		"unarmed_1": {
			ID:          "unarmed_1",
			Name:        "Basic Brawling",
			Description: "Fists hit with +15% accuracy.",
		},
		"unarmed_2": {
			ID:          "unarmed_2",
			Name:        "Skilled Brawling",
			Description: "Fists do +1 damage.",
		},
		"unarmed_3": {
			ID:          "unarmed_3",
			Name:        "Advanced Brawling",
			Description: "Fists hit with an additional 20% accuracy.",
		},
		"unarmed_4": {
			ID:          "unarmed_4",
			Name:        "Shin-Jitsu",
			Description: "Fists do an additional +3 damage.",
		},
	}
}

// parseSkillTree builds the four skill trees from data/skills/_tree.txt.
// Coffee: skill_tree.coffee
func parseSkillTree(text string, skills map[string]*Skill) (map[string]*SkillTree, []string, map[string]*SkillNode, error) {
	type rawLine struct {
		indent int
		text   string
	}
	var lines []rawLine
	indentUnit := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if len(strings.TrimSpace(line)) == 0 {
			continue
		}
		trimmed := strings.TrimLeft(line, " ")
		spaces := len(line) - len(trimmed)
		if spaces > 0 && indentUnit == 0 {
			indentUnit = spaces
		}
		depth := 0
		if indentUnit > 0 {
			if spaces%indentUnit != 0 {
				return nil, nil, nil, fmt.Errorf("skill_tree: bad indent on %q", trimmed)
			}
			depth = spaces / indentUnit
		}
		lines = append(lines, rawLine{indent: depth, text: trimmed})
	}

	trees := make(map[string]*SkillTree)
	var order []string
	nodesByID := make(map[string]*SkillNode)

	var currentTree *SkillTree
	stack := make(map[int]*SkillNode)

	for _, l := range lines {
		if l.indent == 0 {
			var header struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			if err := json.Unmarshal([]byte(l.text), &header); err != nil {
				return nil, nil, nil, fmt.Errorf("skill_tree: header %q: %w", l.text, err)
			}
			currentTree = &SkillTree{
				ID:   header.ID,
				Name: header.Name,
			}
			trees[header.ID] = currentTree
			order = append(order, header.ID)
			clear(stack)
			continue
		}
		if currentTree == nil {
			return nil, nil, nil, fmt.Errorf("skill_tree: skill %q before any tree header", l.text)
		}
		sk, ok := skills[l.text]
		if !ok {
			return nil, nil, nil, fmt.Errorf("skill_tree: unknown skill %q", l.text)
		}
		if _, dup := nodesByID[sk.ID]; dup {
			return nil, nil, nil, fmt.Errorf("skill_tree: duplicate skill %q", sk.ID)
		}
		node := &SkillNode{
			ID:    sk.ID,
			Skill: sk,
		}
		if l.indent == 1 {
			currentTree.Skills = append(currentTree.Skills, node)
		} else {
			parent := stack[l.indent-1]
			if parent == nil {
				return nil, nil, nil, fmt.Errorf("skill_tree: missing parent for %q", sk.ID)
			}
			node.Parent = parent
			parent.Children = append(parent.Children, node)
			for p := parent; p != nil; p = p.Parent {
				node.Ancestors = append(node.Ancestors, p)
			}
		}
		stack[l.indent] = node
		// Clear deeper stack entries from prior branches.
		for d := range stack {
			if d > l.indent {
				delete(stack, d)
			}
		}
		currentTree.All = append(currentTree.All, node)
		nodesByID[sk.ID] = node
	}

	return trees, order, nodesByID, nil
}
