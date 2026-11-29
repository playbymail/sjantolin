// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"errors"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

type devSelectOption struct {
	ID       string
	Label    string
	Selected bool
}

type devPageData struct {
	gameLayoutData
	AddAP           int
	AddHP           int
	ShowDaze        bool
	CenterTile      *store.Tile
	CenterBuilding  *data.Building
	Possessing      bool
	Items           []devSelectOption
	Quantities      []int
	Buildings       []devSelectOption
	Terrains        []devSelectOption
	Regions         []devSelectOption
	Creatures       []devSelectOption
	Settlements     []*store.Settlement
	ErrorMessage    string
}

func (s *server) requireDeveloper(w http.ResponseWriter, r *http.Request) (viewer, bool) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return viewer{}, false
	}
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return viewer{}, false
	}
	if v.Session == nil || v.Character == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return viewer{}, false
	}
	if !v.Session.Developer {
		http.Error(w, "Only developers may access that feature.", http.StatusForbidden)
		return viewer{}, false
	}
	return v, true
}

// handleDevGet renders GET /game/dev.
//
// Coffee: apps/game/routes/dev.coffee
func (s *server) handleDevGet(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}

	var dv *game.DevView
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		dv, err = game.LoadDevView(tx, s.data, v.Character.ID)
		return err
	})
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	items := make([]devSelectOption, 0, len(s.data.Items))
	for _, it := range s.data.Items {
		items = append(items, devSelectOption{ID: it.ID, Label: it.Name})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Label < items[j].Label })

	buildings := make([]devSelectOption, 0, len(s.data.Buildings))
	for _, b := range s.data.Buildings {
		buildings = append(buildings, devSelectOption{ID: b.ID, Label: b.Name})
	}
	sort.Slice(buildings, func(i, j int) bool { return buildings[i].Label < buildings[j].Label })

	terrainIDs := make([]string, 0, len(s.data.Terrains))
	for id := range s.data.Terrains {
		terrainIDs = append(terrainIDs, id)
	}
	sort.Strings(terrainIDs)
	var terrains []devSelectOption
	if dv.CenterTerrain != nil && dv.CenterTerrain.ID == data.DefaultTerrain {
		terrains = append(terrains, devSelectOption{ID: dv.CenterTerrain.ID, Label: dv.CenterTerrain.ID, Selected: true})
	}
	for _, id := range terrainIDs {
		tr := s.data.Terrains[id]
		if tr.Hidden {
			continue
		}
		terrains = append(terrains, devSelectOption{
			ID:       tr.ID,
			Label:    tr.ID,
			Selected: dv.CenterTerrain != nil && tr.ID == dv.CenterTerrain.ID,
		})
	}

	regions := make([]devSelectOption, 0, len(s.data.Regions))
	for _, reg := range s.data.Regions {
		regions = append(regions, devSelectOption{
			ID:       reg.ID,
			Label:    reg.Name,
			Selected: dv.CenterTile.Region == reg.ID,
		})
	}
	sort.Slice(regions, func(i, j int) bool { return regions[i].Label < regions[j].Label })

	creatures := make([]devSelectOption, 0, len(s.data.Creatures))
	for _, cr := range s.data.Creatures {
		creatures = append(creatures, devSelectOption{ID: cr.ID, Label: cr.Name})
	}
	sort.Slice(creatures, func(i, j int) bool { return creatures[i].Label < creatures[j].Label })

	addAP := 0
	if dv.Character.AP() < data.MaxAP {
		addAP = int(math.Ceil(data.MaxAP - dv.Character.AP()))
	}
	addHP := 0
	if dv.Character.HP < 50 {
		addHP = 50 - dv.Character.HP
	}

	vm := devPageData{
		gameLayoutData: gameLayoutData{
			Nav:                 "",
			DisplayName:         s.navbarDisplayName(dv.Character, dv.CharacterSettlement),
			IsDeveloper:         true,
			Character:           dv.Character,
			CharacterSettlement: dv.CharacterSettlement,
		},
		AddAP:          addAP,
		AddHP:          addHP,
		ShowDaze:       dv.Character.HP > 0,
		CenterTile:     dv.CenterTile,
		CenterBuilding: dv.CenterBuilding,
		Possessing:     v.Session.PossessorID != 0,
		Items:          items,
		Quantities:     seq1(100),
		Buildings:      buildings,
		Terrains:       terrains,
		Regions:        regions,
		Creatures:      creatures,
		Settlements:    dv.Settlements,
		ErrorMessage:   r.URL.Query().Get("error"),
	}
	s.templates.renderGame(w, "dev.html", vm)
}

func (s *server) handleDevReplenishAP(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}
	if err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.DevReplenishAP(tx, v.Character.ID)
	}); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game/dev", http.StatusSeeOther)
}

func (s *server) handleDevReplenishHP(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}
	now := s.clock().UTC()
	if err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.DevReplenishHP(tx, now, v.Character.ID)
	}); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game/dev", http.StatusSeeOther)
}

func (s *server) handleDevDaze(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}
	now := s.clock().UTC()
	if err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.DevDaze(tx, now, v.Character.ID)
	}); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game/dev", http.StatusSeeOther)
}

func (s *server) handleDevDestroy(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}
	now := s.clock().UTC()
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.DevDestroyBuilding(tx, s.data, now, s.rng, v.Character.ID)
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game/dev", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game/dev", http.StatusSeeOther)
}

func (s *server) handleDevRemovePlayer(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireDeveloper(w, r); !ok {
		return
	}
	slug := r.PathValue("slug")
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.DevRemovePlayer(tx, slug)
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game/dev", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/rankings/younguns", http.StatusSeeOther)
}

func (s *server) handleDevBan(w http.ResponseWriter, r *http.Request) {
	s.handleDevSetBan(w, r, true)
}

func (s *server) handleDevUnban(w http.ResponseWriter, r *http.Request) {
	s.handleDevSetBan(w, r, false)
}

func (s *server) handleDevSetBan(w http.ResponseWriter, r *http.Request, banned bool) {
	if _, ok := s.requireDeveloper(w, r); !ok {
		return
	}
	slug := r.PathValue("slug")
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.DevSetBanned(tx, slug, banned)
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game/dev", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/profile/"+slug, http.StatusSeeOther)
}

func (s *server) handleDevAnnounce(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireDeveloper(w, r); !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/game/dev", "Invalid request.")
		return
	}
	now := s.clock().UTC()
	if err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.DevAnnounce(tx, now, s.rng, r.FormValue("text"))
	}); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game/dev", http.StatusSeeOther)
}

func (s *server) handleDevTeleportToCoords(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/game/dev", "Invalid Coords")
		return
	}

	var x, y, z int
	var parseErr error
	if coords := strings.TrimSpace(r.FormValue("coords")); coords != "" {
		parts := strings.Split(coords, ",")
		if len(parts) < 2 || len(parts) > 3 {
			redirectWithError(w, r, "/game/dev", "Invalid Coords")
			return
		}
		x, parseErr = strconv.Atoi(strings.TrimSpace(parts[0]))
		if parseErr == nil {
			y, parseErr = strconv.Atoi(strings.TrimSpace(parts[1]))
		}
		if parseErr == nil && len(parts) == 3 {
			z, parseErr = strconv.Atoi(strings.TrimSpace(parts[2]))
		}
	} else if r.FormValue("x") != "" && r.FormValue("y") != "" {
		x, parseErr = strconv.Atoi(strings.TrimSpace(r.FormValue("x")))
		if parseErr == nil {
			y, parseErr = strconv.Atoi(strings.TrimSpace(r.FormValue("y")))
		}
		if parseErr == nil && r.FormValue("z") != "" {
			z, parseErr = strconv.Atoi(strings.TrimSpace(r.FormValue("z")))
		}
	} else {
		redirectWithError(w, r, "/game/dev", "Invalid Coords")
		return
	}
	if parseErr != nil {
		redirectWithError(w, r, "/game/dev", "Invalid Coords")
		return
	}

	now := s.clock().UTC()
	if err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.DevTeleportToCoords(tx, s.data, now, v.Character.ID, x, y, z)
	}); err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game/dev", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game", http.StatusSeeOther)
}

func (s *server) handleDevTeleportToCharacter(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/game/dev", "Invalid target.")
		return
	}
	now := s.clock().UTC()
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.DevTeleportToCharacter(tx, s.data, now, v.Character.ID, r.FormValue("target_name"))
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game/dev", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game", http.StatusSeeOther)
}

func (s *server) handleDevTeleportToRandomTile(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}
	now := s.clock().UTC()
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.DevTeleportToRandomTile(tx, s.data, now, s.rng, v.Character.ID)
	})
	if err != nil {
		if errors.Is(err, game.ErrNoSpawnTile) {
			redirectWithError(w, r, "/game/dev", "No spawnable tile found.")
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game", http.StatusSeeOther)
}

func (s *server) handleDevSpawn(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/game/dev", "Invalid Creature")
		return
	}
	now := s.clock().UTC()
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		_, err := game.DevSpawnCreature(tx, s.data, now, v.Character.ID, r.FormValue("creature"))
		return err
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game/dev", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game/dev", http.StatusSeeOther)
}

func (s *server) handleDevPaint(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/game/dev", "Invalid Terrain")
		return
	}
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.DevPaintTile(tx, s.data, v.Character.X, v.Character.Y, v.Character.Z, r.FormValue("terrain"), r.FormValue("region"))
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game/dev", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game/dev", http.StatusSeeOther)
}

// handleDevPossess switches the developer's session to act as another player.
//
// Coffee: apps/game/routes/dev.coffee
func (s *server) handleDevPossess(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/game/dev", "Invalid target.")
		return
	}
	targetName := strings.TrimSpace(r.FormValue("target_name"))
	if targetName == "" {
		redirectWithError(w, r, "/game/dev", "Invalid target.")
		return
	}

	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		target, err := tx.CharacterByName(targetName)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return &game.UserError{Msg: "Invalid target."}
			}
			return err
		}
		possessorID := v.Session.PossessorID
		if possessorID == 0 {
			possessorID = v.Session.CharacterID
		}
		return tx.UpdateSessionCharacter(v.Session.TokenHash, target.ID, possessorID)
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game/dev", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game", http.StatusSeeOther)
}

// handleDevUnpossess restores the developer's original character after possession.
//
// Coffee: apps/game/routes/dev.coffee
func (s *server) handleDevUnpossess(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}
	if v.Session.PossessorID == 0 {
		redirectWithError(w, r, "/game/dev", "Not currently possessing anyone.")
		return
	}
	if err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return tx.UpdateSessionCharacter(v.Session.TokenHash, v.Session.PossessorID, 0)
	}); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game", http.StatusSeeOther)
}

func (s *server) handleDevMaterialize(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/game/dev", "Invalid item.")
		return
	}
	qty := parseOptionalInt(r.FormValue("quantity"), 1)
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.DevMaterializeItem(tx, s.data, v.Character.ID, r.FormValue("item"), qty)
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game/dev", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game/dev", http.StatusSeeOther)
}

func (s *server) handleDevConstruct(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireDeveloper(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/game/dev", "Invalid building.")
		return
	}
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.DevConstructBuilding(tx, s.data, v.Character.ID, r.FormValue("building"))
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game/dev", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game", http.StatusSeeOther)
}
