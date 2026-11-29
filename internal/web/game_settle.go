// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"

	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

type settlePageData struct {
	gameLayoutData
	TotemCount       int
	NearestTotemDist int
	HutCount         int
	SettlementRadius int
	HutRadius        int
	MinimumHuts      int
	CanSettle        bool
	ErrorMessage     string
}

// handleSettleGet renders the settlement founding eligibility page (GET /game/settle).
//
// Coffee: apps/game/routes/settle.coffee
func (s *server) handleSettleGet(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireGamePlayer(w, r)
	if !ok {
		return
	}

	var sv *game.SettleView
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		sv, err = game.LoadSettleView(tx, v.Character.ID)
		return err
	})
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	vm := settlePageData{
		gameLayoutData: gameLayoutData{
			Nav:                 "game",
			DisplayName:         s.navbarDisplayName(sv.Character, sv.CharacterSettlement),
			IsDeveloper:         v.Session != nil && v.Session.Developer,
			Character:           sv.Character,
			CharacterSettlement: sv.CharacterSettlement,
		},
		TotemCount:       sv.TotemCount,
		NearestTotemDist: sv.NearestTotemDist,
		HutCount:         sv.HutCount,
		SettlementRadius: sv.SettlementRadius,
		HutRadius:        sv.HutRadius,
		MinimumHuts:      sv.MinimumHuts,
		CanSettle:        sv.CanSettle,
		ErrorMessage:     r.URL.Query().Get("error"),
	}
	s.templates.renderGame(w, "settle.html", vm)
}

// handleSettlePost founds a new settlement at the player's current tile (POST /game/settle).
//
// Coffee: apps/game/routes/settle.coffee
func (s *server) handleSettlePost(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireGamePlayer(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/game", "Invalid request.")
		return
	}

	now := s.clock().UTC()
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		_, err := game.FoundSettlement(tx, s.data, now, s.rng, v.Character.ID, r.FormValue("name"))
		return err
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game", http.StatusSeeOther)
}
