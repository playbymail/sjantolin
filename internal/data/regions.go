// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package data

// buildRegions returns all active map regions and their creature spawn weights.
// Coffee: data/regions/*.coffee
func buildRegions() map[string]*Region {
	return map[string]*Region{
		"ferals": {
			ID:   "ferals",
			Name: "The Feral Hills",
			Spawn: map[string]float64{
				"deer":          1,
				"stag":          0.2,
				"mountain_lion": 0.3,
				"boar":          2,
				"wolf":          0.7,
			},
		},
		"gods_glade": {
			ID:            "gods_glade",
			Name:          "Gods' Glade",
			BlockSpawning: true,
		},
		"hermit_lake": {
			ID:   "hermit_lake",
			Name: "Hermit Lake",
			Spawn: map[string]float64{
				"hare":       1.6,
				"goose":      1.8,
				"pheasant":   1,
				"sabretooth": 0.2,
				"crocodile":  0.6,
			},
		},
		"latis_plains": {
			ID:   "latis_plains",
			Name: "Latis Plains",
			Spawn: map[string]float64{
				"buffalo":    1.4,
				"sabretooth": 0.2,
				"mammoth":    0.1,
			},
		},
		"northern_crags": {
			ID:   "northern_crags",
			Name: "Northern Crags",
			Spawn: map[string]float64{
				"boar":       2,
				"wolf":       2,
				"bear":       1,
				"sabretooth": 1,
				"pheasant":   1,
			},
		},
		"westwood": {
			ID:   "westwood",
			Name: "The Westwood",
			Spawn: map[string]float64{
				"boar":      2,
				"beehive":   0.5,
				"wolf":      0.5,
				"bear":      0.2,
				"stag":      1,
				"squirrel":  0.2,
				"crocodile": 0.6,
			},
		},
	}
}
