// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package data

// buildBuildings returns all 25 building definitions.
// Coffee: data/buildings/*.coffee
func buildBuildings() map[string]*Building {
	return map[string]*Building{
		"bakery": {
			ID:       "bakery",
			Name:     "Bakery",
			Size:     "large",
			HP:       100,
			Interior: "_interior_bakery",
			Upgrade:  true,
			Actions:  []string{"write"},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         50,
					Settlement: true,
					Buildings:  []string{"longhouse"},
					Skill:      "masonry",
					Items:      map[string]int{"stone_block": 7},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 35},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    10,
					Skill: "masonry",
					Items: map[string]int{"stone_block": 2},
				},
				Gives: RecipeGives{
					TileHP: 25,
					XP:     map[string]int{"crafter": 5},
				},
			},
			BuiltText: "You build a stone oven in the building, converting it into a bakery.",
		},
		"campfire": {
			ID:    "campfire",
			Name:  "Campfire",
			Size:  "small",
			HP:    25,
			HPMax: 30,
			Recovery: RecoverySpec{
				Present:      true,
				Amount:       0.5,
				RequireAlive: true,
			},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:    3,
					Items: map[string]int{"stick": 4},
				},
				Gives: RecipeGives{
					XP: map[string]int{"wanderer": 3},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    1,
					Items: map[string]int{"stick": 1},
				},
				Gives: RecipeGives{
					TileHP: 5,
					XP:     map[string]int{"wanderer": 1},
				},
			},
			BuiltText:           "You rub two sticks together, gradually heating them up. Eventually you produce a few embers, and soon there is a roaring fire in front of you.",
			HPLabel:             "Intensity",
			RepairButton:        "Add Fuel",
			RepairSuccessYou:    "throw a stick on the fire",
			RepairSuccessNearby: "threw a stick on the fire",
		},
		"cave": {
			ID:           "cave",
			Name:         "Cave",
			Size:         "tiny",
			Exterior:     "_exterior_cave",
			Interior:     "_interior_cave",
			Invulnerable: true,
			Tags:         []string{"no_storm_damage"},
			Recovery: RecoverySpec{
				Present:         true,
				Amount:          0.3,
				RequireAlive:    true,
				RequireInterior: true,
			},
			EnterCost: BuildingEnterCostFixedOne,
			Build: &Recipe{
				Takes: RecipeTakes{Developer: true},
			},
		},
		"cottage_pre": {
			ID:            "cottage_pre",
			Name:          "Cottage Foundation",
			Size:          "small",
			HP:            30,
			UpgradeableTo: []string{"cottage"},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         50,
					Settlement: true,
					Skill:      "masonry",
					Tools:      []string{"masonry_tools"},
					Items:      map[string]int{"stone_block": 6},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 35},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    10,
					Items: map[string]int{"stone_block": 2},
				},
				Gives: RecipeGives{
					TileHP: 10,
					XP:     map[string]int{"crafter": 5},
				},
			},
			BuiltText: "You dig trenches for a foundation, then set to work building the walls of the cottage. It isn't finished yet: you still need to build the roof.",
		},
		"cottage": {
			ID:           "cottage",
			Name:         "Cottage",
			Size:         "small",
			HP:           150,
			Interior:     "_interior_cottage",
			Upgrade:      true,
			Actions:      []string{"write"},
			MaxOccupancy: 4,
			Recovery: RecoverySpec{
				Present:         true,
				Amount:          1,
				RequireAlive:    true,
				RequireInterior: true,
				CheckOccupancy:  true,
			},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         50,
					Buildings:  []string{"cottage_pre"},
					Settlement: true,
					Skill:      "construction",
					Tools:      []string{"stone_carpentry"},
					Items:      map[string]int{"timber": 10},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 35},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    10,
					Skill: "construction",
					Items: map[string]int{"timber": 3},
				},
				Gives: RecipeGives{
					TileHP: 50,
					XP:     map[string]int{"crafter": 5},
				},
			},
			BuiltText: "You build the roof, and the cottage is complete.",
		},
		"field": {
			ID:              "field",
			Name:            "Field",
			Size:            "small",
			HP:              4,
			HPMax:           200,
			IsField:         true,
			BuildSpringOnly: true,
			BuildMaxOveruse: 24,
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:    30,
					Tools: []string{"hoe"},
					Skill: "agriculture",
				},
				Gives: RecipeGives{
					XP: map[string]int{"herbalist": 10},
				},
			},
			BuiltText: "It's tiring work, but you manage to turn over the soil in the area, leaving several furrows in which to plant crops. The newly ploughed soil is rich and fertile.",
		},
		"gate_pre": {
			ID:            "gate_pre",
			Name:          "Gate Foundation",
			Size:          "large",
			HP:            40,
			Exterior:      "_exterior_gate_open",
			UpgradeableTo: []string{"gate"},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         50,
					Settlement: true,
					Skill:      "masonry",
					Tools:      []string{"masonry_tools"},
					Items:      map[string]int{"stone_block": 10},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 35},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    5,
					Items: map[string]int{"stone_block": 2},
				},
				Gives: RecipeGives{
					TileHP: 5,
					XP:     map[string]int{"crafter": 1},
				},
			},
		},
		"gate": {
			ID:       "gate",
			Name:     "Gate",
			Size:     "large",
			HP:       70,
			Upgrade:  true,
			Exterior: "_exterior_gate_closed",
			Actions:  []string{"write"},
			Tags:     []string{"reduced_storm_damage"},
			Recovery: RecoverySpec{
				Present:      true,
				ForceMinimum: true,
			},
			EnterCost: BuildingEnterCostGate,
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         50,
					Settlement: true,
					Buildings:  []string{"gate_pre"},
					Skill:      "construction",
					Tools:      []string{"stone_carpentry"},
					Items:      map[string]int{"timber": 16},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 35},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    20,
					Skill: "construction",
					Items: map[string]int{"timber": 8},
				},
				Gives: RecipeGives{
					TileHP: 10,
					XP:     map[string]int{"crafter": 1},
				},
			},
		},
		"guardstand_pre": {
			ID:            "guardstand_pre",
			Name:          "Guardstand Foundation",
			Size:          "large",
			HP:            40,
			UpgradeableTo: []string{"guardstand"},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         50,
					Developer:  true,
					Settlement: true,
					Skill:      "masonry",
					Tools:      []string{"masonry_tools"},
					Items:      map[string]int{"stone_block": 5},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 35},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    5,
					Items: map[string]int{"stone_block": 1},
				},
				Gives: RecipeGives{
					TileHP: 5,
					XP:     map[string]int{"crafter": 1},
				},
			},
		},
		"guardstand": {
			ID:       "guardstand",
			Name:     "Guardstand",
			Size:     "large",
			HP:       70,
			Upgrade:  true,
			Exterior: "_exterior_wall_low",
			Interior: "_interior_guardstand",
			Actions:  []string{"write"},
			Tags:     []string{"reduced_storm_damage"},
			Recovery: RecoverySpec{
				Present:               true,
				Amount:                0.5,
				RequireAlive:          true,
				RequireInterior:       true,
				RequireSameSettlement: true,
				BrokenZeroOccupancy:   true,
			},
			EnterCost: BuildingEnterCostGuardstand,
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         50,
					Settlement: true,
					Buildings:  []string{"guardstand_pre"},
					Skill:      "construction",
					Tools:      []string{"stone_carpentry"},
					Items:      map[string]int{"timber": 8},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 35},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    5,
					Skill: "construction",
					Items: map[string]int{"stone_block": 1},
				},
				Gives: RecipeGives{
					TileHP: 5,
					XP:     map[string]int{"crafter": 1},
				},
			},
		},
		"hospital": {
			ID:           "hospital",
			Name:         "Hospital",
			Size:         "large",
			HP:           100,
			Interior:     "_interior_hospital",
			Upgrade:      true,
			Actions:      []string{"write"},
			MaxOccupancy: 8,
			Recovery: RecoverySpec{
				Present:               true,
				Amount:                0.5,
				DazedAmount:           1,
				MedicineAmount:        1,
				RequireInterior:       true,
				CheckOccupancy:        true,
				RequireSameSettlement: true,
			},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         25,
					Settlement: true,
					Buildings:  []string{"longhouse"},
					Skill:      "hospitaller",
					Items:      map[string]int{"thyme": 7, "bark": 7, "poultice": 7},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 25},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    10,
					Skill: "hospitaller",
					Items: map[string]int{"thyme": 2, "bark": 2, "poultice": 2},
				},
				Gives: RecipeGives{
					TileHP: 25,
					XP:     map[string]int{"crafter": 5},
				},
			},
			BuiltText: "You organise your medicinal supplies and establish a hospital in this building.",
		},
		"hut": {
			ID:            "hut",
			Name:          "Hut",
			Size:          "tiny",
			HP:            50,
			Interior:      "_interior_hut",
			Actions:       []string{"write"},
			MaxOccupancy:  2,
			UpgradeableTo: []string{"shrine_fertility", "shrine_hunter"},
			Recovery: RecoverySpec{
				Present:         true,
				Amount:          0.5,
				RequireAlive:    true,
				RequireInterior: true,
				CheckOccupancy:  true,
			},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:    40,
					Skill: "construction",
					Items: map[string]int{"stick": 20, "staff": 5},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 25},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    4,
					Items: map[string]int{"stick": 2},
				},
				Gives: RecipeGives{
					TileHP: 15,
					XP:     map[string]int{"crafter": 3},
				},
			},
			BuiltText: "Planting the tall staves in the ground, you weave in the sticks to build a crude wooden hut.",
		},
		"kiln": {
			ID:   "kiln",
			Name: "Kiln",
			Size: "small",
			HP:   75,
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         50,
					Settlement: true,
					Tools:      []string{"masonry_tools"},
					Skill:      "masonry",
					Items:      map[string]int{"stone_block": 7},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 35},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    15,
					Tools: []string{"masonry_tools"},
					Skill: "masonry",
					Items: map[string]int{"stone_block": 1},
				},
				Gives: RecipeGives{
					TileHP: 25,
					XP:     map[string]int{"crafter": 5},
				},
			},
			BuiltText: "Digging a small firepit in the ground, you build a stone covering around and over it, creating a kiln.",
		},
		"longhouse_pre": {
			ID:            "longhouse_pre",
			Name:          "Longhouse Foundation",
			Size:          "large",
			HP:            30,
			UpgradeableTo: []string{"longhouse"},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         50,
					Settlement: true,
					Skill:      "construction",
					Tools:      []string{"stone_carpentry"},
					Items:      map[string]int{"timber": 12},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 35},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    10,
					Items: map[string]int{"timber": 4},
				},
				Gives: RecipeGives{
					TileHP: 5,
					XP:     map[string]int{"crafter": 5},
				},
			},
			BuiltText: "You dig trenches for a foundation, then set to work building the walls of the longhouse. It isn't finished yet: you still need to build the roof.",
		},
		"longhouse": {
			ID:            "longhouse",
			Name:          "Longhouse",
			Size:          "large",
			HP:            75,
			Interior:      "_interior_longhouse",
			Upgrade:       true,
			Actions:       []string{"write"},
			MaxOccupancy:  8,
			UpgradeableTo: []string{"bakery", "hospital", "workshop"},
			Recovery: RecoverySpec{
				Present:               true,
				Amount:                0.5,
				RequireAlive:          true,
				RequireInterior:       true,
				CheckOccupancy:        true,
				RequireSameSettlement: true,
			},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         50,
					Settlement: true,
					Buildings:  []string{"longhouse_pre"},
					Skill:      "construction",
					Tools:      []string{"stone_carpentry"},
					Items:      map[string]int{"timber": 12},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 35},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    10,
					Skill: "construction",
					Items: map[string]int{"timber": 4},
				},
				Gives: RecipeGives{
					TileHP: 20,
					XP:     map[string]int{"crafter": 5},
				},
			},
			BuiltText: "You build the roof, and the longhouse is complete.",
		},
		"ruins": {
			ID:           "ruins",
			Name:         "Ruins",
			Size:         "small",
			Exterior:     "_exterior_ruins",
			Interior:     "_interior_ruins",
			Invulnerable: true,
			Tags:         []string{"no_storm_damage"},
			Recovery: RecoverySpec{
				Present:         true,
				Amount:          0.3,
				RequireAlive:    true,
				RequireInterior: true,
			},
			EnterCost: BuildingEnterCostFixedOne,
			Build: &Recipe{
				Takes: RecipeTakes{Developer: true},
			},
		},
		"shrine_fertility": {
			ID:           "shrine_fertility",
			Name:         "Fertility Shrine",
			Size:         "small",
			HP:           50,
			Interior:     "_interior_shrine_fertility",
			Upgrade:      true,
			MaxOccupancy: 1,
			Actions:      []string{"write"},
			Recovery: RecoverySpec{
				Present:         true,
				Amount:          0.5,
				RequireAlive:    true,
				RequireInterior: true,
				CheckOccupancy:  true,
			},
			Build: &Recipe{
				Takes: RecipeTakes{
					Developer:  true,
					AP:         50,
					Settlement: true,
					Buildings:  []string{"hut"},
					Skill:      "divine_inspiration",
					Items: map[string]int{
						"pot_water":    3,
						"wheat":        10,
						"sickle_stone": 3,
						"poultice":     10,
						"tea":          10,
					},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 50},
				},
			},
			// Note: CoffeeScript had typos "water_pot" and "stone_sickle"; fixed to
			// "pot_water" and "sickle_stone" (see PORTING.md section 7).
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    10,
					Skill: "divine_inspiration",
					Items: map[string]int{
						"timber":       4,
						"pot_water":    1,
						"wheat":        3,
						"sickle_stone": 1,
						"poultice":     1,
					},
				},
				Gives: RecipeGives{
					TileHP: 5,
					XP:     map[string]int{"crafter": 5},
				},
			},
			BuiltText: "Placing your offerings on a small altar, you ask for the blessings of the spirits of fertility. You sense that they are pleased with your gifts; this building is now a fertility shrine.",
		},
		"shrine_hunter": {
			ID:           "shrine_hunter",
			Name:         "Hunter's Shrine",
			Size:         "small",
			HP:           100,
			Interior:     "_interior_shrine_hunter",
			Upgrade:      true,
			MaxOccupancy: 1,
			Actions:      []string{"write"},
			Sacrifice: map[string]SacrificeSpec{
				"ivory_tusk": {Count: 1, Favor: 1},
			},
			Recovery: RecoverySpec{
				Present:         true,
				Amount:          0.5,
				RequireAlive:    true,
				RequireInterior: true,
				CheckOccupancy:  true,
			},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         50,
					Settlement: true,
					Buildings:  []string{"hut"},
					Skill:      "divine_inspiration",
					Items: map[string]int{
						"pelt":        1,
						"pelt_small":  1,
						"pelt_wolf":   1,
						"pelt_lion":   1,
						"pelt_bear":   1,
						"pelt_croc":   1,
						"sabre_tooth": 2,
						"horn":        2,
						"antler":      2,
						"spear_stone": 3,
					},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 50},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    10,
					Skill: "divine_inspiration",
					Items: map[string]int{
						"timber":      4,
						"pelt":        1,
						"sabre_tooth": 1,
						"horn":        1,
						"spear_stone": 1,
					},
				},
				Gives: RecipeGives{
					TileHP: 25,
					XP:     map[string]int{"crafter": 5},
				},
			},
			BuiltText: "Incanting the ritual words of the hunter's song, you make your offering to the animal spirits. You sense that they are pleased with your gifts; this building is now a shrine for all hunters.",
		},
		"signpost": {
			ID:      "signpost",
			Name:    "Signpost",
			Size:    "tiny",
			HP:      5,
			Actions: []string{"write"},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:    8,
					Skill: "trailblazing",
					Items: map[string]int{"timber": 2},
				},
				Gives: RecipeGives{
					XP: map[string]int{"wanderer": 5},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    5,
					Items: map[string]int{"timber": 1},
				},
				Gives: RecipeGives{
					TileHP: 5,
					XP:     map[string]int{"wanderer": 1},
				},
			},
			BuiltText: "You build a signpost.",
		},
		"stockpile": {
			ID:      "stockpile",
			Name:    "Stockpile",
			Size:    "tiny",
			HP:      25,
			Actions: []string{"take_building", "give_building", "write"},
			Tags:    []string{"visible_inventory", "inventory_doesnt_decay", "guard_take"},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:    10,
					Skill: "trailblazing",
					Items: map[string]int{"stone": 8},
				},
				Gives: RecipeGives{
					XP: map[string]int{"wanderer": 10},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    5,
					Skill: "trailblazing",
					Items: map[string]int{"stone": 1},
				},
				Gives: RecipeGives{
					TileHP: 10,
					XP:     map[string]int{"wanderer": 1},
				},
			},
			BuiltText: "You stake out a stockpile on the ground.",
		},
		"stonemasonry": {
			ID:       "stonemasonry",
			Name:     "Stonemasonry",
			Size:     "large",
			HP:       100,
			Interior: "_interior_stonemasonry",
			Upgrade:  true,
			Actions:  []string{"write"},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         35,
					Settlement: true,
					Buildings:  []string{"workshop"},
					Skill:      "masonry",
					Items:      map[string]int{"boulder": 2, "stone": 6, "masonry_tools": 4},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 25},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    10,
					Skill: "masonry",
					Items: map[string]int{"boulder": 2},
				},
				Gives: RecipeGives{
					TileHP: 25,
					XP:     map[string]int{"crafter": 5},
				},
			},
			BuiltText: "You assemble work benches and organise your tools, setting up a stonemasonry in this building.",
		},
		"totem": {
			ID:                     "totem",
			Name:                   "Totem Pole",
			Size:                   "small",
			HP:                     250,
			Tags:                   []string{"no_storm_damage"},
			Actions:                []string{"settlement_join", "settlement_kick"},
			BuildRedirectsToSettle: true,
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:    30,
					Skill: "settling",
					Items: map[string]int{"log": 1},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    10,
					Items: map[string]int{"log": 1},
				},
				Gives: RecipeGives{
					TileHP: 25,
					XP:     map[string]int{"crafter": 5},
				},
			},
		},
		"trail": {
			ID:        "trail",
			Name:      "Trail",
			Size:      "tiny",
			HP:        3,
			Exterior:  "dirt",
			EnterCost: BuildingEnterCostTrail,
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         20,
					Skill:      "trailblazing",
					TerrainTag: "trail",
					Tools:      []string{"axe_hand"},
				},
				Gives: RecipeGives{
					XP: map[string]int{"wanderer": 12},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP: 10,
				},
				Gives: RecipeGives{
					TileHP: 1,
					XP:     map[string]int{"wanderer": 1},
				},
			},
			BuiltText: "It's tiring work, but you manage to remove the turf in the area, leaving a dirt track.",
		},
		"wall": {
			ID:       "wall",
			Name:     "Wall",
			Size:     "tiny",
			HP:       80,
			Exterior: "_exterior_wall",
			Actions:  []string{"write"},
			Tags:     []string{"reduced_storm_damage"},
			Recovery: RecoverySpec{
				Present:      true,
				ForceMinimum: true,
			},
			EnterCost: BuildingEnterCostWall,
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         50,
					Settlement: true,
					Skill:      "masonry",
					Tools:      []string{"masonry_tools"},
					Items:      map[string]int{"stone_block": 8},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 35},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    5,
					Skill: "masonry",
					Items: map[string]int{"stone_block": 1},
				},
				Gives: RecipeGives{
					TileHP: 10,
					XP:     map[string]int{"crafter": 10},
				},
			},
		},
		"workshop": {
			ID:            "workshop",
			Name:          "Workshop",
			Size:          "large",
			HP:            100,
			Interior:      "_interior_workshop",
			Upgrade:       true,
			Actions:       []string{"write"},
			UpgradeableTo: []string{"stonemasonry"},
			Build: &Recipe{
				Takes: RecipeTakes{
					AP:         25,
					Settlement: true,
					Buildings:  []string{"longhouse"},
					Skill:      "artisanship",
					Items:      map[string]int{"timber": 6, "stone_carpentry": 4},
				},
				Gives: RecipeGives{
					XP: map[string]int{"crafter": 25},
				},
			},
			Repair: &Recipe{
				Takes: RecipeTakes{
					AP:    10,
					Skill: "artisanship",
					Items: map[string]int{"timber": 2},
				},
				Gives: RecipeGives{
					TileHP: 25,
					XP:     map[string]int{"crafter": 5},
				},
			},
			BuiltText: "You assemble work benches and organise your tools, setting up a workshop in this building.",
		},
	}
}
