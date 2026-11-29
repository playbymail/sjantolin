// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// MapView holds the 9x9 map grid and player context for GET /game/map.
//
// Coffee: apps/game/routes/map.coffee
type MapView struct {
	Time                GameTime
	Character           *store.Character
	CharacterSettlement *store.Settlement
	HasTracking         bool
	HasTriage           bool
	Grid                [9][9]TileView
	Center              TileView
}

// LoadMapView loads the 9x9 map view centered on charID.
// When the character owns the `tracking` skill, people, creatures, adjacent
// movement directions, and AP costs are populated on the grid cells.
//
// Coffee: apps/game/routes/map.coffee
func LoadMapView(tx *store.Tx, d *data.Data, now time.Time, charID int) (*MapView, error) {
	now = now.UTC()
	gt := Calendar(now)
	cutoff := ActivePlayerCutoff(now)

	char, err := tx.CharacterByID(charID)
	if err != nil {
		return nil, err
	}
	skillSet, err := loadSkillSet(tx, char.ID)
	if err != nil {
		return nil, err
	}
	items, err := tx.CharacterItems(char.ID)
	if err != nil {
		return nil, err
	}
	weight := CalculateWeight(d, items)

	var charSettlement *store.Settlement
	if char.SettlementID != 0 {
		s, err := tx.SettlementByID(char.SettlementID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		charSettlement = s
	}

	hasTracking := skillSet["tracking"]
	minX, maxX := char.X-4, char.X+4
	minY, maxY := char.Y-4, char.Y+4

	tiles, err := tx.TilesInRect(minX, maxX, minY, maxY, char.Z)
	if err != nil {
		return nil, err
	}
	type xy struct{ x, y int }
	tileMap := make(map[xy]*store.Tile, len(tiles))
	for _, t := range tiles {
		tileMap[xy{t.X, t.Y}] = t
	}

	peopleByTile := make(map[xy][]*store.Character)
	creaturesByTile := make(map[xy][]TileCreature)
	if hasTracking {
		charsInRect, err := tx.CharactersInRect(minX, maxX, minY, maxY, char.Z)
		if err != nil {
			return nil, err
		}
		for _, c := range charsInRect {
			pos := xy{c.X, c.Y}
			if c.IsCreature {
				if cr := d.Creatures[c.CreatureType]; cr != nil {
					creaturesByTile[pos] = append(creaturesByTile[pos], TileCreature{Character: c, Creature: cr})
				}
				continue
			}
			if !IsVisiblePlayer(c, cutoff) {
				continue
			}
			if c.ID != char.ID {
				peopleByTile[pos] = append(peopleByTile[pos], c)
			}
		}
	}

	tileOrSynthetic := func(x, y int) *store.Tile {
		if t := tileMap[xy{x, y}]; t != nil {
			return t
		}
		return &store.Tile{
			X:       x,
			Y:       y,
			Z:       char.Z,
			Terrain: defaultTerrainForZ(char.Z),
		}
	}

	centerTile := tileOrSynthetic(char.X, char.Y)

	buildCell := func(t *store.Tile, withNav bool) TileView {
		b, tr := ResolveTileBuildingAndTerrain(d, t)
		pos := xy{t.X, t.Y}
		tv := TileView{
			Tile:     t,
			Terrain:  tr,
			Building: b,
			Style:    tr.StyleFor(gt.Season),
			IsCenter: t.X == char.X && t.Y == char.Y,
		}
		if hasTracking {
			tv.People = peopleByTile[pos]
			tv.Creatures = creaturesByTile[pos]
			if withNav {
				dx, dy := t.X-char.X, t.Y-char.Y
				switch {
				case dx == -1 && dy == -1:
					tv.Direction = "nw"
				case dx == 0 && dy == -1:
					tv.Direction = "n"
				case dx == 1 && dy == -1:
					tv.Direction = "ne"
				case dx == -1 && dy == 0:
					tv.Direction = "w"
				case dx == 1 && dy == 0:
					tv.Direction = "e"
				case dx == -1 && dy == 1:
					tv.Direction = "sw"
				case dx == 0 && dy == 1:
					tv.Direction = "s"
				case dx == 1 && dy == 1:
					tv.Direction = "se"
				case dx == 0 && dy == 0 && char.Z == 0 && b != nil && b.Interior != "":
					tv.Direction = "in"
				case dx == 0 && dy == 0 && char.Z == 1:
					tv.Direction = "out"
				}
				cost, ok := CostToEnter(d, char, weight, skillSet, centerTile, t, gt.Season)
				tv.Cost = cost
				tv.Passable = ok && !tr.Blocked
			}
		}
		return tv
	}

	var grid [9][9]TileView
	for row := range 9 {
		y := minY + row
		for col := range 9 {
			x := minX + col
			grid[row][col] = buildCell(tileOrSynthetic(x, y), true)
		}
	}

	return &MapView{
		Time:                gt,
		Character:           char,
		CharacterSettlement: charSettlement,
		HasTracking:         hasTracking,
		HasTriage:           skillSet["triage"],
		Grid:                grid,
		Center:              buildCell(centerTile, false),
	}, nil
}
