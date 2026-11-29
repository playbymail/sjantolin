// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package data

// buildCreatures returns all 15 wildlife creature definitions.
// Coffee: data/creatures/*.coffee
func buildCreatures() map[string]*Creature {
	return map[string]*Creature{
		"bear": {
			ID:          "bear",
			Name:        "bear",
			Plural:      "bears",
			HP:          200,
			HabitatTags: []string{"trees"},
			Reactions: []CreatureReaction{
				{Threshold: 0.08, Kind: ReactionFlee},
				{Threshold: 0.38, Kind: ReactionCounterAttack, Accuracy: 1, Damage: 3},
			},
			Loot:        map[string]int{"pelt_bear": 1, "meat_raw": 20},
			ButcherLoot: map[string]int{"pelt_bear": 1, "meat_raw": 25},
		},
		"beehive": {
			ID:          "beehive",
			Name:        "beehive",
			Plural:      "beehives",
			HP:          20,
			Immobile:    true,
			HabitatTags: []string{"trees"},
			Reactions: []CreatureReaction{
				{Threshold: 0.80, Kind: ReactionCounterAttack, Accuracy: 1, Damage: 1},
			},
			Loot:        map[string]int{"honeycomb": 3},
			ButcherLoot: map[string]int{"honeycomb": 3},
		},
		"boar": {
			ID:          "boar",
			Name:        "wild boar",
			Plural:      "wild boars",
			HP:          20,
			HabitatTags: []string{"trees"},
			Reactions: []CreatureReaction{
				{Threshold: 0.25, Kind: ReactionFlee},
				{Threshold: 0.75, Kind: ReactionCounterAttack, Accuracy: 1, Damage: 2},
			},
			Loot:        map[string]int{"pelt": 1, "meat_raw": 3},
			ButcherLoot: map[string]int{"pelt": 1, "meat_raw": 4},
		},
		"buffalo": {
			ID:          "buffalo",
			Name:        "buffalo",
			Plural:      "buffalo",
			HP:          100,
			HabitatTags: []string{"open"},
			Reactions: []CreatureReaction{
				{Threshold: 0.15, Kind: ReactionFlee},
				{Threshold: 0.55, Kind: ReactionCounterAttack, Accuracy: 1, Damage: 4},
			},
			Loot:        map[string]int{"pelt": 1, "horn": 2, "meat_raw": 20},
			ButcherLoot: map[string]int{"pelt": 1, "horn": 2, "meat_raw": 25},
		},
		"crocodile": {
			ID:          "crocodile",
			Name:        "crocodile",
			Plural:      "crocodiles",
			HP:          100,
			HabitatTags: []string{"wetland", "shallow"},
			Reactions: []CreatureReaction{
				{Threshold: 0.10, Kind: ReactionFlee},
				{Threshold: 0.50, Kind: ReactionCounterAttack, Accuracy: 1, Damage: 5},
			},
			Loot:        map[string]int{"pelt_croc": 1, "meat_raw": 7},
			ButcherLoot: map[string]int{"pelt_croc": 1, "meat_raw": 9},
		},
		"deer": {
			ID:          "deer",
			Name:        "deer",
			Plural:      "deer",
			HP:          30,
			HabitatTags: []string{"trees", "open"},
			Reactions: []CreatureReaction{
				{Threshold: 0.60, Kind: ReactionFlee},
			},
			Loot:        map[string]int{"pelt": 1, "meat_raw": 8},
			ButcherLoot: map[string]int{"pelt": 1, "meat_raw": 10},
		},
		"goose": {
			ID:          "goose",
			Name:        "goose",
			Plural:      "geese",
			HP:          15,
			HabitatTags: []string{"wetland", "shallow", "deep"},
			Reactions: []CreatureReaction{
				{Threshold: 0.60, Kind: ReactionFlee},
			},
			Loot:        map[string]int{"meat_raw": 3},
			ButcherLoot: map[string]int{"meat_raw": 4},
		},
		"hare": {
			ID:          "hare",
			Name:        "hare",
			Plural:      "hares",
			HP:          10,
			HabitatTags: []string{"open"},
			Reactions: []CreatureReaction{
				{Threshold: 0.10, Kind: ReactionCounterAttack, Accuracy: 1, Damage: 1},
				{Threshold: 0.90, Kind: ReactionFlee},
			},
			Loot:        map[string]int{"pelt_small": 1, "meat_raw": 2},
			ButcherLoot: map[string]int{"pelt_small": 1, "meat_raw": 3},
		},
		"mammoth": {
			ID:          "mammoth",
			Name:        "mammoth",
			Plural:      "mammoths",
			HP:          750,
			HabitatTags: []string{"open"},
			Reactions: []CreatureReaction{
				{Threshold: 0.15, Kind: ReactionFlee},
				{Threshold: 0.85, Kind: ReactionCounterAttack, Accuracy: 1, Damage: 8},
			},
			Loot:        map[string]int{"ivory_tusk": 2, "meat_raw": 65},
			ButcherLoot: map[string]int{"ivory_tusk": 2, "meat_raw": 82},
		},
		"mountain_lion": {
			ID:          "mountain_lion",
			Name:        "mountain lion",
			Plural:      "mountain lions",
			HP:          70,
			HabitatTags: []string{"open", "hill"},
			Reactions: []CreatureReaction{
				{Threshold: 0.45, Kind: ReactionCounterAttack, Accuracy: 1, Damage: 3},
			},
			Loot:        map[string]int{"pelt_lion": 1, "meat_raw": 8},
			ButcherLoot: map[string]int{"pelt_lion": 1, "meat_raw": 10},
		},
		"pheasant": {
			ID:          "pheasant",
			Name:        "pheasant",
			Plural:      "pheasants",
			HP:          10,
			HabitatTags: []string{"trees"},
			Reactions: []CreatureReaction{
				{Threshold: 0.60, Kind: ReactionFlee},
			},
			Loot:        map[string]int{"meat_raw": 3},
			ButcherLoot: map[string]int{"meat_raw": 4},
		},
		"sabretooth": {
			ID:          "sabretooth",
			Name:        "sabretooth tiger",
			Plural:      "sabretooth tigers",
			HP:          100,
			HabitatTags: []string{"trees"},
			Reactions: []CreatureReaction{
				{Threshold: 0.45, Kind: ReactionCounterAttack, Accuracy: 1, Damage: 5},
			},
			Loot:        map[string]int{"pelt": 1, "sabre_tooth": 2, "meat_raw": 10},
			ButcherLoot: map[string]int{"pelt": 1, "sabre_tooth": 2, "meat_raw": 13},
		},
		"squirrel": {
			ID:          "squirrel",
			Name:        "squirrel",
			Plural:      "squirrels",
			HP:          6,
			HabitatTags: []string{"trees"},
			Reactions: []CreatureReaction{
				{Threshold: 0.10, Kind: ReactionCounterAttack, Accuracy: 1, Damage: 1},
				{Threshold: 0.90, Kind: ReactionFlee},
			},
			Loot:        map[string]int{"pelt_small": 1, "meat_raw": 1},
			ButcherLoot: map[string]int{"pelt_small": 1, "meat_raw": 2},
		},
		"stag": {
			ID:          "stag",
			Name:        "stag",
			Plural:      "stags",
			HP:          45,
			HabitatTags: []string{"trees", "open"},
			Reactions: []CreatureReaction{
				{Threshold: 0.60, Kind: ReactionFlee},
			},
			Loot:        map[string]int{"pelt": 1, "antler": 2, "meat_raw": 10},
			ButcherLoot: map[string]int{"pelt": 1, "antler": 2, "meat_raw": 13},
		},
		"wolf": {
			ID:          "wolf",
			Name:        "wolf",
			Plural:      "wolves",
			HP:          50,
			HabitatTags: []string{"trees", "open"},
			Reactions: []CreatureReaction{
				{Threshold: 0.45, Kind: ReactionCounterAttack, Accuracy: 1, Damage: 3},
			},
			Loot:        map[string]int{"pelt_wolf": 1, "meat_raw": 6},
			ButcherLoot: map[string]int{"pelt_wolf": 1, "meat_raw": 8},
		},
	}
}
