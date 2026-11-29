// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

func (s *server) requireGamePlayer(w http.ResponseWriter, r *http.Request) (viewer, bool) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return viewer{}, false
	}
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return viewer{}, false
	}
	if v.Character == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return viewer{}, false
	}
	if v.Character.Banned {
		s.templates.renderStandalone(w, "banned.html", bannedViewData{Email: v.Character.Email})
		return viewer{}, false
	}
	return v, true
}

func redirectWithError(w http.ResponseWriter, r *http.Request, dest, msg string) {
	http.Redirect(w, r, dest+"?error="+url.QueryEscape(msg), http.StatusSeeOther)
}

func parseOptionalInt(raw string, def int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return n
}

// handleMoveEnter handles POST /game/move/enter.
//
// Coffee: apps/game/routes/move.coffee
func (s *server) handleMoveEnter(w http.ResponseWriter, r *http.Request) {
	s.doMove(w, r, "enter")
}

// handleMoveExit handles POST /game/move/exit.
//
// Coffee: apps/game/routes/move.coffee
func (s *server) handleMoveExit(w http.ResponseWriter, r *http.Request) {
	s.doMove(w, r, "exit")
}

// handleMoveDirection handles POST /game/move/{direction}.
//
// Coffee: apps/game/routes/move.coffee
func (s *server) handleMoveDirection(w http.ResponseWriter, r *http.Request) {
	s.doMove(w, r, r.PathValue("direction"))
}

func (s *server) doMove(w http.ResponseWriter, r *http.Request, direction string) {
	v, ok := s.requireGamePlayer(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/game", "Invalid request.")
		return
	}
	// An unknown direction is a malformed request; refuse it before it can
	// use up the move cooldown (issue #3).
	if !game.IsMoveDirection(direction) {
		redirectWithError(w, r, "/game", "Invalid direction.")
		return
	}
	if !s.moveCooldown.Allow(v.Character.ID) {
		redirectWithError(w, r, "/game", "You must wait before moving again.")
		return
	}

	now := s.clock().UTC()
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.Move(tx, s.data, now, v.Character.ID, direction)
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, "/game", msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if r.FormValue("redirect") == "map" {
		http.Redirect(w, r, "/game/map", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/game", http.StatusSeeOther)
}

// handleAction dispatches POST /game/actions/{action_key}.
//
// Coffee: apps/game/routes/actions.coffee
func (s *server) handleAction(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireGamePlayer(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/game", "Invalid request.")
		return
	}
	actionKey := r.PathValue("action_key")
	charID := v.Character.ID
	params := game.ActionParams{
		Item:     r.FormValue("item"),
		TargetID: parseOptionalInt(r.FormValue("target"), 0),
		Quantity: parseOptionalInt(r.FormValue("quantity"), 1),
		Count:    parseOptionalInt(r.FormValue("count"), 1),
		Recipe:   r.FormValue("recipe"),
		Building: r.FormValue("building"),
		Message:  r.FormValue("message"),
		// The cooldowns are recorded only after the action passes its
		// availability, daze, and AP checks (issue #3). As in the original,
		// the action cooldown is recorded before the 60 s attack_building
		// cooldown is checked.
		Admit: func() error {
			if !s.actionCooldown.Allow(charID) {
				return &game.UserError{Msg: "You must wait before taking another action."}
			}
			if actionKey == "attack_building" && !s.attackBuildingCooldown.Allow(charID) {
				return &game.UserError{Msg: "You must wait before attacking a building again."}
			}
			return nil
		},
	}

	now := s.clock().UTC()
	var res game.ActionResult
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		var err error
		res, err = game.ExecuteAction(tx, s.data, now, s.rng, v.Character.ID, actionKey, params)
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

	dest := "/game"
	if res.Redirect != "" {
		dest = res.Redirect
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}
