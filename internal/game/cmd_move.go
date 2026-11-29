// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"math"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// IsMoveDirection reports whether direction is one Move understands:
// "enter", "exit", or one of the eight compass directions.
func IsMoveDirection(direction string) bool {
	switch direction {
	case "enter", "exit", "nw", "n", "ne", "w", "e", "sw", "s", "se":
		return true
	}
	return false
}

// Move moves charID in direction ("enter", "exit", "nw", "n", "ne", "w", "e",
// "sw", "s", "se"), checking terrain/building passability and charging AP.
//
// Coffee: commands/move.coffee
// Coffee: apps/game/routes/move.coffee
func Move(tx *store.Tx, d *data.Data, now time.Time, charID int, direction string) error {
	now = now.UTC()
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return err
	}

	oldTile, err := loadTileOrSynthetic(tx, char.X, char.Y, char.Z)
	if err != nil {
		return err
	}

	var toX, toY, toZ int
	switch direction {
	case "enter":
		if char.Z != 0 {
			return userError("Invalid Direction")
		}
		var building *data.Building
		if oldTile.Building != "" {
			building = d.Buildings[oldTile.Building]
		}
		if building == nil || building.Interior == "" {
			return userError("Invalid Direction")
		}
		toX, toY, toZ = char.X, char.Y, 1
	case "exit":
		if char.Z != 1 {
			return userError("Invalid Direction")
		}
		toX, toY, toZ = char.X, char.Y, 0
	case "nw":
		if char.Z != 0 {
			return userError("Invalid Direction")
		}
		toX, toY, toZ = char.X-1, char.Y-1, char.Z
	case "n":
		if char.Z != 0 {
			return userError("Invalid Direction")
		}
		toX, toY, toZ = char.X, char.Y-1, char.Z
	case "ne":
		if char.Z != 0 {
			return userError("Invalid Direction")
		}
		toX, toY, toZ = char.X+1, char.Y-1, char.Z
	case "w":
		if char.Z != 0 {
			return userError("Invalid Direction")
		}
		toX, toY, toZ = char.X-1, char.Y, char.Z
	case "e":
		if char.Z != 0 {
			return userError("Invalid Direction")
		}
		toX, toY, toZ = char.X+1, char.Y, char.Z
	case "sw":
		if char.Z != 0 {
			return userError("Invalid Direction")
		}
		toX, toY, toZ = char.X-1, char.Y+1, char.Z
	case "s":
		if char.Z != 0 {
			return userError("Invalid Direction")
		}
		toX, toY, toZ = char.X, char.Y+1, char.Z
	case "se":
		if char.Z != 0 {
			return userError("Invalid Direction")
		}
		toX, toY, toZ = char.X+1, char.Y+1, char.Z
	default:
		return userError("Invalid direction.")
	}

	newTile, err := loadTileOrSynthetic(tx, toX, toY, toZ)
	if err != nil {
		return err
	}

	_, toTerrain := ResolveTileBuildingAndTerrain(d, newTile)
	if toTerrain != nil && toTerrain.Blocked {
		return userError("You cannot move there.")
	}

	skills, err := loadSkillSet(tx, char.ID)
	if err != nil {
		return err
	}
	_, items, err := loadItemMap(tx, char.ID)
	if err != nil {
		return err
	}
	weight := CalculateWeight(d, items)

	apCost, ok := CostToEnter(d, char, weight, skills, oldTile, newTile, Calendar(now).Season)
	if !ok {
		return userError("You cannot move there.")
	}
	apCostMilli := int(math.Round(apCost * 1000.0))
	if char.APMilli < apCostMilli {
		return userError("Insufficient AP")
	}

	if err := ChargeAP(tx, char, apCost, now); err != nil {
		return err
	}
	return Teleport(tx, d, now, char, toX, toY, toZ)
}
