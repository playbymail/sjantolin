// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"
	"sort"
	"strings"

	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

type mapPageData struct {
	gameLayoutData
	SeasonLower string
	Grid        [9][9]gridCellView
}

type terrainRowView struct {
	ID    string
	Style string
}

type terrainsPageData struct {
	gameLayoutData
	Terrains []terrainRowView
}

// handleMap renders the 9x9 world map view (GET /game/map).
//
// Coffee: apps/game/routes/map.coffee
func (s *server) handleMap(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireGamePlayer(w, r)
	if !ok {
		return
	}

	now := s.clock().UTC()
	var mv *game.MapView
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		mv, err = game.LoadMapView(tx, s.data, now, v.Character.ID)
		return err
	})
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	var grid [9][9]gridCellView
	for row := range 9 {
		for col := range 9 {
			cell := mv.Grid[row][col]
			gc := gridCellView{
				IsCenter:    cell.IsCenter,
				NoSeason:    cell.Terrain != nil && cell.Terrain.NoSeason,
				Style:       cell.Style,
				Direction:   cell.Direction,
				Passable:    cell.Passable,
				ShowCost:    cell.Direction != "" && cell.Passable && cell.Cost != 1,
				CostText:    formatRounded(cell.Cost),
				PeopleCount: len(cell.People),
			}
			if cell.Building != nil {
				gc.BuildingName = cell.Building.Name
			}
			for _, tc := range cell.Creatures {
				gc.Creatures = append(gc.Creatures, gridCreatureView{
					Name:   tc.Creature.Name,
					ShowHP: mv.HasTriage && tc.Character.HP < tc.Character.HPMax,
					HP:     tc.Character.HP,
					HPMax:  tc.Character.HPMax,
				})
			}
			grid[row][col] = gc
		}
	}

	vm := mapPageData{
		gameLayoutData: gameLayoutData{
			Nav:                 "map",
			DisplayName:         s.navbarDisplayName(mv.Character, mv.CharacterSettlement),
			IsDeveloper:         v.Session != nil && v.Session.Developer,
			Character:           mv.Character,
			CharacterSettlement: mv.CharacterSettlement,
		},
		SeasonLower: strings.ToLower(string(mv.Time.Season)),
		Grid:        grid,
	}
	s.templates.renderGame(w, "map.html", vm)
}

// handleTerrains renders the terrain style reference table (GET /game/terrains).
//
// Coffee: apps/game/routes/map.coffee
func (s *server) handleTerrains(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireGamePlayer(w, r)
	if !ok {
		return
	}

	var charSettlement *store.Settlement
	if v.Character.SettlementID != 0 {
		_ = s.store.View(r.Context(), func(tx *store.Tx) error {
			st, err := tx.SettlementByID(v.Character.SettlementID)
			if err == nil {
				charSettlement = st
			}
			return nil
		})
	}

	season := game.Calendar(s.clock().UTC()).Season
	ids := make([]string, 0, len(s.data.Terrains))
	for id := range s.data.Terrains {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	rows := make([]terrainRowView, len(ids))
	for i, id := range ids {
		tr := s.data.Terrains[id]
		rows[i] = terrainRowView{
			ID:    tr.ID,
			Style: tr.StyleFor(season),
		}
	}

	vm := terrainsPageData{
		gameLayoutData: gameLayoutData{
			Nav:                 "",
			DisplayName:         s.navbarDisplayName(v.Character, charSettlement),
			IsDeveloper:         v.Session != nil && v.Session.Developer,
			Character:           v.Character,
			CharacterSettlement: charSettlement,
		},
		Terrains: rows,
	}
	s.templates.renderGame(w, "terrains.html", vm)
}
