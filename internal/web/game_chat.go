// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"

	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

type chatPageData struct {
	gameLayoutData
	Page         int
	PrevPage     int
	NextPage     int
	HasMore      bool
	ChatOrigin   string
	ChatTip      string
	ErrorMessage string
	Messages     []chatMessageView
}

func (s *server) navbarDisplayName(char *store.Character, settlement *store.Settlement) string {
	if char == nil {
		return ""
	}
	if char.Title != "" {
		if badge := s.data.Badges[char.Title]; badge != nil {
			return char.Name + badge.Title
		}
	}
	if settlement != nil {
		return char.Name + " from " + settlement.Name
	}
	return char.Name
}

// handleChatGet renders paginated chat and event history (GET /game/chat).
//
// Coffee: apps/game/routes/chat.coffee
func (s *server) handleChatGet(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireGamePlayer(w, r)
	if !ok {
		return
	}
	page := parseOptionalInt(r.URL.Query().Get("page"), 1)
	if page < 1 {
		redirectWithError(w, r, "/game", "Invalid Page")
		return
	}

	now := s.clock().UTC()
	var cv *game.ChatPageView
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		cv, err = game.LoadChatPage(tx, v.Character.ID, page, game.ChatPageSize)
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

	msgs := make([]chatMessageView, len(cv.Messages))
	for i, m := range cv.Messages {
		msgs[i] = buildChatMessageView(s.data, m, cv.Character.ID, cv.HasTriage, now)
	}

	vm := chatPageData{
		gameLayoutData: gameLayoutData{
			Nav:                 "chat",
			DisplayName:         s.navbarDisplayName(cv.Character, cv.CharacterSettlement),
			IsDeveloper:         v.Session != nil && v.Session.Developer,
			Character:           cv.Character,
			CharacterSettlement: cv.CharacterSettlement,
		},
		Page:         cv.Page,
		PrevPage:     cv.Page - 1,
		NextPage:     cv.Page + 1,
		HasMore:      len(cv.Messages) == cv.PageSize,
		ChatOrigin:   "history",
		ChatTip:      chatEntryTips[s.rng.IntN(len(chatEntryTips))],
		ErrorMessage: r.URL.Query().Get("error"),
		Messages:     msgs,
	}
	s.templates.renderGame(w, "chat.html", vm)
}

// handleChatPost parses and delivers a chat message (POST /game/chat).
//
// Coffee: apps/game/routes/chat.coffee
func (s *server) handleChatPost(w http.ResponseWriter, r *http.Request) {
	v, ok := s.requireGamePlayer(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "/game", "Invalid request.")
		return
	}

	origin := r.FormValue("origin")
	dest := "/game"
	if origin == "history" {
		dest = "/game/chat"
	}

	// The CoffeeScript original had no chat throttle; one player could flood
	// every active player's message list (an /ooc line is stored once per
	// recipient). See PORTING.md section 7.
	if !s.chatCooldown.Allow(v.Character.ID) {
		redirectWithError(w, r, dest, "You must wait before speaking again.")
		return
	}

	now := s.clock().UTC()
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.ParseAndSendChat(tx, now, s.rng, v.Character.ID, r.FormValue("text"))
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			redirectWithError(w, r, dest, msg)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, dest, http.StatusSeeOther)
}
