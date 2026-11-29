// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// TileCreature pairs a wildlife character row with its static Creature definition.
type TileCreature struct {
	Character *store.Character
	Creature  *data.Creature
}

// TileView is one cell on the game map grid (or the center tile).
type TileView struct {
	Tile      *store.Tile
	Terrain   *data.Terrain
	Building  *data.Building
	Style     string
	IsCenter  bool
	Direction string // "", "nw", "n", "ne", "w", "e", "sw", "s", "se", "in", "out"
	Cost      float64
	Passable  bool
	People    []*store.Character // visible players on this tile excluding the viewer
	Creatures []TileCreature
	Items     []store.ItemStack
}

// GameMessage pairs a ChatMessage row with its decoded MessagePayload.
type GameMessage struct {
	Raw     store.ChatMessage
	Payload MessagePayload
}

// GameView holds all read-only state required to render /game.
//
// Coffee: apps/game/routes/game.coffee
type GameView struct {
	Time                GameTime
	Character           *store.Character
	CharacterSettlement *store.Settlement // nil if unaffiliated
	Skills              []string
	SkillSet            map[string]bool
	Items               []store.ItemStack
	Weight              int
	Encumbrance         string
	HungerDebuff        float64
	Recovery            float64

	Grid             [5][5]TileView
	Center           TileView
	CenterSettlement *store.Settlement // nil if center tile is unincorporated
	Exterior         *store.Tile       // z=0 tile when character is inside (z=1)
	Building         *data.Building    // building on center tile, if any
	Terrain          *data.Terrain     // resolved terrain of center tile

	Actions  *AvailableActions
	Messages []GameMessage
}

// LoadGameView loads the complete read-only state for /game inside tx.
//
// Coffee: apps/game/routes/game.coffee, apps/game/middleware/auth.coffee
func LoadGameView(tx *store.Tx, d *data.Data, now time.Time, charID int) (*GameView, error) {
	now = now.UTC()
	gt := Calendar(now)
	cutoff := ActivePlayerCutoff(now)

	char, err := tx.CharacterByID(charID)
	if err != nil {
		return nil, err
	}
	skills, err := tx.CharacterSkills(char.ID)
	if err != nil {
		return nil, err
	}
	skillSet := make(map[string]bool, len(skills))
	for _, s := range skills {
		skillSet[s] = true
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

	// Fetch tiles and occupants for the 5x5 grid around (char.X, char.Y, char.Z).
	minX, maxX := char.X-2, char.X+2
	minY, maxY := char.Y-2, char.Y+2
	tiles, err := tx.TilesInRect(minX, maxX, minY, maxY, char.Z)
	if err != nil {
		return nil, err
	}
	type xy struct{ x, y int }
	tileMap := make(map[xy]*store.Tile, len(tiles))
	for _, t := range tiles {
		tileMap[xy{t.X, t.Y}] = t
	}

	charsInRect, err := tx.CharactersInRect(minX, maxX, minY, maxY, char.Z)
	if err != nil {
		return nil, err
	}
	peopleByTile := make(map[xy][]*store.Character)
	creaturesByTile := make(map[xy][]TileCreature)
	centerVisibleAll := 0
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
		if c.X == char.X && c.Y == char.Y {
			centerVisibleAll++
		}
		if c.ID != char.ID {
			peopleByTile[pos] = append(peopleByTile[pos], c)
		}
	}

	// Ensure center tile exists (synthetic default tile if missing from DB).
	centerTile := tileMap[xy{char.X, char.Y}]
	if centerTile == nil {
		defTerrain := data.DefaultTerrain
		if char.Z == 1 {
			defTerrain = "nothing"
		}
		centerTile = &store.Tile{
			X:       char.X,
			Y:       char.Y,
			Z:       char.Z,
			Terrain: defTerrain,
		}
	}
	centerItems, err := tx.TileItems(centerTile.X, centerTile.Y, centerTile.Z)
	if err != nil {
		return nil, err
	}

	var exterior *store.Tile
	if char.Z != 0 {
		ext, err := tx.TileAt(char.X, char.Y, 0)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		exterior = ext
	}

	var centerSettlement *store.Settlement
	if centerTile.SettlementID != 0 {
		if charSettlement != nil && charSettlement.ID == centerTile.SettlementID {
			centerSettlement = charSettlement
		} else {
			s, err := tx.SettlementByID(centerTile.SettlementID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return nil, err
			}
			centerSettlement = s
		}
	}

	var dazedMembers []*store.Character
	if centerSettlement != nil && centerSettlement.LeaderID == char.ID && centerTile.Building == "totem" {
		dazedMembers, err = tx.DazedPlayersInSettlement(centerSettlement.ID)
		if err != nil {
			return nil, err
		}
	}

	rawMsgs, err := tx.MessagesForRecipient(char.ID, 0, 25)
	if err != nil {
		return nil, err
	}
	msgs := make([]GameMessage, len(rawMsgs))
	for i, m := range rawMsgs {
		payload, err := DecodeMessagePayload(m.PayloadJSON)
		if err != nil {
			// Gracefully fall back to empty payload on malformed historical JSON.
			payload = MessagePayload{}
		}
		msgs[i] = GameMessage{Raw: m, Payload: payload}
	}

	buildTileView := func(t *store.Tile, withNav bool) TileView {
		b, tr := ResolveTileBuildingAndTerrain(d, t)
		pos := xy{t.X, t.Y}
		isCenter := t.X == char.X && t.Y == char.Y
		tv := TileView{
			Tile:      t,
			Terrain:   tr,
			Building:  b,
			Style:     tr.StyleFor(gt.Season),
			IsCenter:  isCenter,
			People:    peopleByTile[pos],
			Creatures: creaturesByTile[pos],
		}
		if isCenter {
			tv.Items = centerItems
		}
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
		return tv
	}

	var grid [5][5]TileView
	for row := range 5 {
		y := minY + row
		for col := range 5 {
			x := minX + col
			t := tileMap[xy{x, y}]
			if t == nil {
				defTerrain := data.DefaultTerrain
				if char.Z == 1 {
					defTerrain = "nothing"
				}
				t = &store.Tile{X: x, Y: y, Z: char.Z, Terrain: defTerrain}
			}
			grid[row][col] = buildTileView(t, true)
		}
	}

	centerView := buildTileView(centerTile, false)
	recovery := CalculateRecovery(d, char, skillSet, centerTile, centerVisibleAll)
	actions := ComputeAvailableActions(ActionInput{
		Data:           d,
		Now:            now,
		Season:         gt.Season,
		Character:      char,
		Skills:         skillSet,
		Items:          items,
		Tile:           centerTile,
		TileItems:      centerItems,
		VisiblePeople:  centerView.People,
		Creatures:      creaturesToChars(centerView.Creatures),
		TileSettlement: centerSettlement,
		DazedMembers:   dazedMembers,
	})

	return &GameView{
		Time:                gt,
		Character:           char,
		CharacterSettlement: charSettlement,
		Skills:              skills,
		SkillSet:            skillSet,
		Items:               items,
		Weight:              weight,
		Encumbrance:         MeasureWeight(weight),
		HungerDebuff:        CalculateHungerDebuff(char, centerTile),
		Recovery:            recovery,
		Grid:                grid,
		Center:              centerView,
		CenterSettlement:    centerSettlement,
		Exterior:            exterior,
		Building:            centerView.Building,
		Terrain:             centerView.Terrain,
		Actions:             actions,
		Messages:            msgs,
	}, nil
}

func creaturesToChars(list []TileCreature) []*store.Character {
	out := make([]*store.Character, len(list))
	for i, tc := range list {
		out[i] = tc.Character
	}
	return out
}
