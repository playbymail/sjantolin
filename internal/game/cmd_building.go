// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"math"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// CreateBuilding constructs or upgrades building on outsideTile (z=0) and, if
// the building defines an interior, creates or updates the z=1 interior tile.
//
// Coffee: commands/create_building.coffee
func CreateBuilding(tx *store.Tx, outsideTile *store.Tile, building *data.Building, hq bool) error {
	if outsideTile == nil || outsideTile.Z != 0 {
		return userError("You cannot build a building inside a building.")
	}
	if building == nil {
		return userError("Invalid Building")
	}
	if outsideTile.Building != "" && !building.Upgrade {
		return userError("There is already a building here.")
	}
	if _, err := tx.EnsureTile(outsideTile.X, outsideTile.Y, 0, defaultTerrainForZ(0)); err != nil {
		return err
	}
	if err := tx.SetTileBuilding(outsideTile.X, outsideTile.Y, 0, building.ID, building.HP, hq); err != nil {
		return err
	}
	outsideTile.Building = building.ID
	outsideTile.HP = building.HP
	outsideTile.HQ = hq

	if building.Interior != "" {
		if err := tx.UpsertTile(outsideTile.X, outsideTile.Y, 1, building.Interior, outsideTile.Region); err != nil {
			return err
		}
		if err := tx.SetTileBuilding(outsideTile.X, outsideTile.Y, 1, building.ID, 0, false); err != nil {
			return err
		}
		if outsideTile.SettlementID != 0 {
			if err := tx.SetTileSettlement(outsideTile.X, outsideTile.Y, 1, outsideTile.SettlementID); err != nil {
				return err
			}
		}
	}
	return nil
}

// recalculateTileRecoveries refreshes recovery_milli for all non-creature players on tile.
func recalculateTileRecoveries(tx *store.Tx, d *data.Data, now time.Time, tile *store.Tile) error {
	chars, err := tx.CharactersAt(tile.X, tile.Y, tile.Z)
	if err != nil {
		return err
	}
	cutoff := ActivePlayerCutoff(now)
	occupants := 0
	for _, c := range chars {
		if IsVisiblePlayer(c, cutoff) {
			occupants++
		}
	}
	for _, c := range chars {
		if c.IsCreature {
			continue
		}
		skills, err := loadSkillSet(tx, c.ID)
		if err != nil {
			return err
		}
		rec := CalculateRecovery(d, c, skills, tile, occupants)
		if err := tx.UpdateCharacterRecovery(c.ID, int(math.Round(rec*1000.0))); err != nil {
			return err
		}
	}
	return nil
}
