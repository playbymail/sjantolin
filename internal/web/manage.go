// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

const allChatPageSize = 50

type manageMapPageData struct {
	DefaultTerrain string
}

type manageAllChatPageData struct {
	Messages []string
	Page     int
	PrevPage int
	NextPage int
	HasMore  bool
}

type manageAPITile struct {
	X            int    `json:"x"`
	Y            int    `json:"y"`
	Z            int    `json:"z"`
	Terrain      string `json:"terrain"`
	SettlementID string `json:"settlement_id,omitempty"`
	Region       string `json:"region,omitempty"`
}

type manageAPITerrain struct {
	ID     string `json:"id"`
	Hidden bool   `json:"hidden"`
	Style  string `json:"style"`
}

type manageAPIRegion struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type manageAPISettlement struct {
	ID   string `json:"_id"`
	Name string `json:"name"`
}

type manageAPIMetadata struct {
	Terrains    []manageAPITerrain    `json:"terrains"`
	Regions     []manageAPIRegion     `json:"regions"`
	Settlements []manageAPISettlement `json:"settlements"`
}

// requireManageDev enforces apps/manage/middleware/auth.coffee:
// non-developers receive 403 Forbidden.
func (s *server) requireManageDev(w http.ResponseWriter, r *http.Request) (viewer, bool) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return viewer{}, false
	}
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return viewer{}, false
	}
	if v.Session == nil || !v.Session.Developer {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return viewer{}, false
	}
	if v.Character == nil {
		http.Redirect(w, r, "/?msg=auth", http.StatusSeeOther)
		return viewer{}, false
	}
	return v, true
}

// handleManageIndex redirects GET /manage to /manage/map.
//
// Coffee: apps/manage/routes/index.coffee
func (s *server) handleManageIndex(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireManageDev(w, r); !ok {
		return
	}
	http.Redirect(w, r, "/manage/map", http.StatusSeeOther)
}

// handleManageMap renders GET /manage/map.
//
// Coffee: apps/manage/routes/map.coffee
func (s *server) handleManageMap(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireManageDev(w, r); !ok {
		return
	}
	s.templates.renderManage(w, "manage_map.html", manageMapPageData{
		DefaultTerrain: data.DefaultTerrain,
	})
}

// handleManageAPIMapGet serves GET /manage/api/map.
//
// Coffee: apps/manage/routes/map.coffee
func (s *server) handleManageAPIMapGet(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireManageDev(w, r); !ok {
		return
	}
	var tiles []*store.Tile
	if err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		tiles, err = tx.AllTilesByZ(0)
		return err
	}); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	out := make([]manageAPITile, 0, len(tiles))
	for _, t := range tiles {
		if t.Terrain == data.DefaultTerrain && t.SettlementID == 0 && t.Building == "" {
			continue
		}
		item := manageAPITile{
			X:       t.X,
			Y:       t.Y,
			Z:       t.Z,
			Terrain: t.Terrain,
			Region:  t.Region,
		}
		if t.SettlementID != 0 {
			item.SettlementID = strconv.Itoa(t.SettlementID)
		}
		out = append(out, item)
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(out)
}

// handleManageAPIMapPost handles POST /manage/api/map to paint or create a tile.
//
// Coffee: apps/manage/routes/map.coffee
func (s *server) handleManageAPIMapPost(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireManageDev(w, r); !ok {
		return
	}

	var x, y int
	var terrain, region string

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "application/json") {
		var body struct {
			X       int    `json:"x"`
			Y       int    `json:"y"`
			Terrain string `json:"terrain"`
			Region  string `json:"region"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		x, y, terrain, region = body.X, body.Y, body.Terrain, body.Region
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var err error
		x, err = strconv.Atoi(strings.TrimSpace(r.FormValue("x")))
		if err != nil {
			http.Error(w, "invalid x", http.StatusBadRequest)
			return
		}
		y, err = strconv.Atoi(strings.TrimSpace(r.FormValue("y")))
		if err != nil {
			http.Error(w, "invalid y", http.StatusBadRequest)
			return
		}
		terrain = r.FormValue("terrain")
		region = r.FormValue("region")
	}

	var created bool
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		var err error
		created, err = game.ManagePaintTile(tx, s.data, x, y, terrain, region)
		return err
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			http.Error(w, msg, http.StatusBadRequest)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if created {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleManageAPIMetadata serves GET /manage/api/map/metadata.
//
// Coffee: apps/manage/routes/map.coffee
func (s *server) handleManageAPIMetadata(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireManageDev(w, r); !ok {
		return
	}
	var settlements []*store.Settlement
	if err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		settlements, err = tx.AllSettlements()
		return err
	}); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	season := game.Calendar(s.clock().UTC()).Season

	terrainIDs := make([]string, 0, len(s.data.Terrains))
	for id := range s.data.Terrains {
		terrainIDs = append(terrainIDs, id)
	}
	sort.Strings(terrainIDs)
	terrains := make([]manageAPITerrain, len(terrainIDs))
	for i, id := range terrainIDs {
		tr := s.data.Terrains[id]
		terrains[i] = manageAPITerrain{
			ID:     tr.ID,
			Hidden: tr.Hidden,
			Style:  tr.StyleFor(season),
		}
	}

	regionIDs := make([]string, 0, len(s.data.Regions))
	for id := range s.data.Regions {
		regionIDs = append(regionIDs, id)
	}
	sort.Strings(regionIDs)
	regions := make([]manageAPIRegion, len(regionIDs))
	for i, id := range regionIDs {
		reg := s.data.Regions[id]
		regions[i] = manageAPIRegion{
			ID:   reg.ID,
			Name: reg.Name,
		}
	}

	outSettlements := make([]manageAPISettlement, len(settlements))
	for i, st := range settlements {
		outSettlements[i] = manageAPISettlement{
			ID:   strconv.Itoa(st.ID),
			Name: st.Name,
		}
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(manageAPIMetadata{
		Terrains:    terrains,
		Regions:     regions,
		Settlements: outSettlements,
	})
}

// handleManageAPIMapTSV exports non-default exterior tiles as TSV (GET /manage/api/map.tsv).
//
// Coffee: apps/manage/routes/map.coffee
func (s *server) handleManageAPIMapTSV(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireManageDev(w, r); !ok {
		return
	}
	var tiles []*store.Tile
	if err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		tiles, err = tx.AllTilesByZ(0)
		return err
	}); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	var sb strings.Builder
	sb.WriteString("X\tY\tRegion\tTerrain\n")
	first := true
	for _, t := range tiles {
		if t.Terrain == data.DefaultTerrain {
			continue
		}
		if !first {
			sb.WriteByte('\n')
		}
		first = false
		region := t.Region
		if region == "" {
			region = "no-region"
		}
		fmt.Fprintf(&sb, "%d\t%d\t%s\t%s", t.X, t.Y, region, t.Terrain)
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=shintolin.tsv")
	_, _ = w.Write([]byte(sb.String()))
}

// handleManageAllChat renders paginated social chat audit logs (GET /manage/allchat).
//
// Coffee: apps/manage/routes/allchat.coffee
func (s *server) handleManageAllChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireManageDev(w, r); !ok {
		return
	}
	page := parseOptionalInt(r.URL.Query().Get("page"), 1)
	if page < 1 {
		page = 1
	}

	var groups []store.AllChatGroup
	if err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		groups, err = tx.AllSocialChatGroups((page-1)*allChatPageSize, allChatPageSize)
		return err
	}); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	formatted := make([]string, len(groups))
	for i, g := range groups {
		b, err := json.MarshalIndent(g, "", "  ")
		if err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		formatted[i] = string(b)
	}

	s.templates.renderManage(w, "manage_allchat.html", manageAllChatPageData{
		Messages: formatted,
		Page:     page,
		PrevPage: page - 1,
		NextPage: page + 1,
		HasMore:  len(groups) == allChatPageSize,
	})
}
