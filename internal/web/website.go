// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"errors"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

type renderedReleaseNote struct {
	Anchor        string
	FormattedDate string
	HTML          template.HTML
}

type pageData struct {
	LoggedIn         bool
	IsDeveloper      bool
	CurrentCharacter *store.Character
	Time             game.GameTime
}

type homeSettlementOption struct {
	ID       int
	Name     string
	Slug     string
	Selected bool
}

type homeViewData struct {
	pageData
	Message              string
	SquareCount          int
	SettlementCount      int
	ActiveCharacterCount int
	NewestPlayer         *store.Character
	Settlements          []homeSettlementOption
	LatestReleaseNote    *renderedReleaseNote
	ServerTime           string
}

type loginViewData struct {
	Message string
}

type updatesViewData struct {
	pageData
	Updates []renderedReleaseNote
}

type discordViewData struct {
	pageData
	Username string
}

type sotgViewData struct {
	pageData
	HTML template.HTML
}

func (s *server) basePageData(v viewer) pageData {
	return pageData{
		LoggedIn:         v.Character != nil,
		IsDeveloper:      v.Session != nil && v.Session.Developer,
		CurrentCharacter: v.Character,
		Time:             game.Calendar(s.clock()),
	}
}

func (s *server) loadAndTrack(w http.ResponseWriter, r *http.Request) (viewer, bool) {
	v, err := s.loadViewer(r.Context(), r)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return viewer{}, false
	}
	if err := s.trackHit(r.Context(), r, v); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return viewer{}, false
	}
	return v, true
}

func (s *server) checkRateLimit(w http.ResponseWriter, r *http.Request, limiter *rateLimiter) bool {
	ip := clientIP(r, s.trustProxy)
	allowed, retryAfter := limiter.Allow(ip)
	if !allowed {
		secs := int(math.Ceil(retryAfter.Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		http.Error(w, "too many requests, please try again later", http.StatusTooManyRequests)
		return false
	}
	return true
}

// handleHome renders the front page with world stats, open settlements,
// registration form, and the latest release note.
//
// Coffee: apps/website/routes/home.coffee
func (s *server) handleHome(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return
	}
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}

	now := s.clock().UTC()
	cutoff := game.ActivePlayerCutoff(now)

	var (
		squareCount int
		activeCount int
		settlements []*store.Settlement
		memberCount map[int]int
		younguns    []*store.Character
	)
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		squareCount, err = tx.CountTiles()
		if err != nil {
			return err
		}
		activeCount, err = tx.CountActivePlayers(cutoff)
		if err != nil {
			return err
		}
		settlements, err = tx.AllSettlements()
		if err != nil {
			return err
		}
		memberCount, err = tx.SettlementMemberCounts()
		if err != nil {
			return err
		}
		younguns, err = tx.NewestActivePlayers(cutoff, 10)
		return err
	})
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	activeSettlementCount := 0
	var open []game.OpenSettlement
	for _, st := range settlements {
		if st.Destroyed != nil {
			continue
		}
		activeSettlementCount++
		if st.Open {
			open = append(open, game.OpenSettlement{
				Settlement:  st,
				MemberCount: memberCount[st.ID],
			})
		}
	}

	selectedID := 0
	if wantSlug := strings.TrimSpace(r.URL.Query().Get("settlement")); wantSlug != "" {
		for _, os := range open {
			if os.Settlement.Slug == wantSlug {
				selectedID = os.Settlement.ID
				break
			}
		}
	}
	if selectedID == 0 && len(open) > 0 {
		if chosen := game.SelectOpenSettlement(open, s.rng); chosen != nil {
			selectedID = chosen.Settlement.ID
		}
	}

	options := make([]homeSettlementOption, 0, len(open))
	for _, os := range open {
		options = append(options, homeSettlementOption{
			ID:       os.Settlement.ID,
			Name:     os.Settlement.Name,
			Slug:     os.Settlement.Slug,
			Selected: os.Settlement.ID == selectedID,
		})
	}

	data := homeViewData{
		pageData:             s.basePageData(v),
		Message:              r.URL.Query().Get("msg"),
		SquareCount:          squareCount,
		SettlementCount:      activeSettlementCount,
		ActiveCharacterCount: activeCount,
		Settlements:          options,
		ServerTime:           formatServerTime(now),
	}
	if len(younguns) > 0 {
		data.NewestPlayer = younguns[0]
	}
	if len(s.releaseNotes) > 0 {
		data.LatestReleaseNote = &s.releaseNotes[0]
	}

	s.templates.renderStandalone(w, "home.html", data)
}

// handleUpdates renders all embedded release notes newest first.
//
// Coffee: apps/website/routes/home.coffee
func (s *server) handleUpdates(w http.ResponseWriter, r *http.Request) {
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}
	s.templates.renderPage(w, "updates.html", updatesViewData{
		pageData: s.basePageData(v),
		Updates:  s.releaseNotes,
	})
}

// handleFAQ renders the static FAQ page.
//
// Coffee: apps/website/routes/content.coffee
func (s *server) handleFAQ(w http.ResponseWriter, r *http.Request) {
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}
	s.templates.renderPage(w, "faq.html", s.basePageData(v))
}

// handleDiscord renders the Discord invite and widget page.
//
// Coffee: apps/website/routes/content.coffee
func (s *server) handleDiscord(w http.ResponseWriter, r *http.Request) {
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}
	username := ""
	if v.Character != nil {
		username = v.Character.Name
	}
	s.templates.renderPage(w, "discord.html", discordViewData{
		pageData: s.basePageData(v),
		Username: username,
	})
}

// handleSotG renders the embedded 2015-07-17 State of the Game post.
//
// Coffee: apps/website/routes/content.coffee
func (s *server) handleSotG(w http.ResponseWriter, r *http.Request) {
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}
	s.templates.renderPage(w, "sotg.html", sotgViewData{
		pageData: s.basePageData(v),
		HTML:     s.sotgHTML,
	})
}

// handleLoginGet renders the login form.
//
// Coffee: apps/website/routes/login.coffee
func (s *server) handleLoginGet(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.loadAndTrack(w, r); !ok {
		return
	}
	s.templates.renderStandalone(w, "login.html", loginViewData{
		Message: r.URL.Query().Get("msg"),
	})
}

// handleLoginPost verifies credentials, creates a server-side session, and redirects to /game.
//
// Coffee: apps/website/routes/login.coffee
func (s *server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return
	}
	if !s.checkRateLimit(w, r, s.loginLimiter) {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	email := r.FormValue("email")
	password := r.FormValue("password")

	var char *store.Character
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		char, err = game.Authorize(tx, email, password)
		return err
	})
	if err != nil {
		if errors.Is(err, game.ErrBadCredentials) {
			http.Redirect(w, r, "/login?msg=bad_pw", http.StatusSeeOther)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if err := s.createSession(r.Context(), w, r, char); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game", http.StatusSeeOther)
}

// handleResetPassword renders the password reset info page.
//
// Coffee: apps/website/routes/login.coffee
func (s *server) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.loadAndTrack(w, r); !ok {
		return
	}
	s.templates.renderStandalone(w, "reset_password.html", nil)
}

// handleLogout destroys the server-side session, clears the cookie, and redirects home.
// Changed from GET to POST under CrossOriginProtection per PORTING.md section 5.5.
//
// Coffee: apps/website/routes/logout.coffee
func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if s.store != nil {
		if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
			hash := hashSessionToken(cookie.Value)
			_ = s.store.Update(r.Context(), func(tx *store.Tx) error {
				return tx.DeleteSession(hash)
			})
		}
	}
	s.clearSessionCookie(w, r)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// handleRegister validates registration inputs, creates the character, starts a
// session, and redirects to /game.
//
// Coffee: apps/website/routes/register.coffee
func (s *server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return
	}
	if !s.checkRateLimit(w, r, s.registerLimiter) {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	settlementID := 0
	if raw := strings.TrimSpace(r.FormValue("settlement")); raw != "" {
		if id, err := strconv.Atoi(raw); err == nil && id > 0 {
			settlementID = id
		}
	}

	req := game.RegisterRequest{
		Username:     r.FormValue("username"),
		Email:        r.FormValue("email"),
		Password:     r.FormValue("password"),
		Password2:    r.FormValue("password_2"),
		SettlementID: settlementID,
		BcryptCost:   s.bcryptCost,
	}

	now := s.clock().UTC()
	var char *store.Character
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		var err error
		char, err = game.Register(tx, s.data, s.rng, now, req)
		return err
	})
	if err != nil {
		if code, ok := registerErrorCode(err); ok {
			http.Redirect(w, r, "/?msg="+url.QueryEscape(code), http.StatusSeeOther)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if err := s.createSession(r.Context(), w, r, char); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/game", http.StatusSeeOther)
}

func registerErrorCode(err error) (string, bool) {
	for _, target := range []error{
		game.ErrEmailTaken,
		game.ErrNameTaken,
		game.ErrTooShort,
		game.ErrTooLong,
		game.ErrInvalidName,
		game.ErrInvalidEmail,
		game.ErrPasswordMismatch,
		game.ErrSettlementDestroyed,
		game.ErrSettlementClosed,
		game.ErrNoSpawnTile,
	} {
		if errors.Is(err, target) {
			return target.Error(), true
		}
	}
	return "", false
}

// handleGameStub serves an auth-protected landing page at /game until Phase 4
// implements the full read-only game screen.
func (s *server) handleGameStub(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return
	}
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}
	if v.Character == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	s.templates.renderPage(w, "game_stub.html", s.basePageData(v))
}

func renderAllReleaseNotes() ([]renderedReleaseNote, error) {
	notes, err := loadAndRenderReleaseNotes()
	if err != nil {
		return nil, err
	}
	return notes, nil
}

func loadAndRenderReleaseNotes() ([]renderedReleaseNote, error) {
	rawNotes, err := loadRawReleaseNotes()
	if err != nil {
		return nil, err
	}
	out := make([]renderedReleaseNote, 0, len(rawNotes))
	for _, n := range rawNotes {
		rendered, err := RenderMarkdown(n.Markdown)
		if err != nil {
			return nil, fmt.Errorf("render release note %s: %w", n.Date.Format("2006-01-02"), err)
		}
		out = append(out, renderedReleaseNote{
			Anchor:        strconv.FormatInt(n.Date.UnixMilli(), 10),
			FormattedDate: formatOrdinalDate(n.Date),
			HTML:          rendered,
		})
	}
	return out, nil
}

func defaultRateLimit(cfg RateLimitConfig, limit int, window time.Duration) RateLimitConfig {
	if cfg.Limit == 0 && cfg.Window == 0 {
		return RateLimitConfig{Limit: limit, Window: window}
	}
	return cfg
}
