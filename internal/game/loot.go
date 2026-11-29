// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"fmt"
	"sort"

	"github.com/playbymail/sjantolin/internal/data"
)

// DefineLootTable returns a fresh map of item odds adjusted by default
// diminishing returns (6->0.75, 12->0.5, 18->nil) when diminishing is true.
//
// Coffee: queries/loot_table_define.coffee
func DefineLootTable(baseOdds map[string]float64, searches int, diminishing bool) map[string]float64 {
	if len(baseOdds) == 0 {
		return nil
	}
	mod := 1.0
	if diminishing {
		switch {
		case searches >= 18:
			return nil
		case searches >= 12:
			mod = 0.5
		case searches >= 6:
			mod = 0.75
		}
	}
	out := make(map[string]float64, len(baseOdds))
	for k, v := range baseOdds {
		out[k] = v * mod
	}
	return out
}

// ProcessLootTable rolls against odds (in deterministic sorted key order) and
// returns the winning item ID (or "" if nothing rolled) and the total odds.
//
// Coffee: queries/process_loot_table.coffee
func ProcessLootTable(odds map[string]float64, rng *Rand) (string, float64, error) {
	if len(odds) == 0 {
		return "", 0, nil
	}
	keys := make([]string, 0, len(odds))
	for k := range odds {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	total := 0.0
	type entry struct {
		key        string
		cumulative float64
	}
	weighted := make([]entry, 0, len(keys))
	for _, k := range keys {
		total += odds[k]
		weighted = append(weighted, entry{key: k, cumulative: total})
	}
	if total > 1.0+1e-9 {
		return "", total, fmt.Errorf("total odds over 100%% (%v)", total)
	}
	r := rng.Float64()
	for _, e := range weighted {
		if r < e.cumulative {
			return e.key, total, nil
		}
	}
	return "", total, nil
}

// CalculateBroken rolls each tool's break_odds and returns the slice of tools that broke.
//
// Coffee: queries/calculate_broken.coffee
func CalculateBroken(d *data.Data, tools []string, rng *Rand) []string {
	var broken []string
	for _, toolID := range tools {
		it := d.Items[toolID]
		if it != nil && it.BreakOdds > 0 && rng.Float64() <= it.BreakOdds {
			broken = append(broken, toolID)
		}
	}
	return broken
}
