// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

type profileTitleOption struct {
	Key      string
	Label    string
	Selected bool
}

type profileBadgeView struct {
	Name string
}

type profileViewData struct {
	pageData
	Character         *store.Character
	FullTitleName     string
	BioHTML           template.HTML
	HasBio            bool
	Settlement        *store.Settlement
	SettlementRole    string
	SettlementRoleCls string
	SettlementJoined  string
	Badges            []profileBadgeView
	Level             int
	JoinedTooltip     string
	JoinedFromNow     string
	AliveTooltip      string
	AliveFromNow      string
	LastActiveTooltip string
	LastActiveFromNow string
	PlayedFor         string
	AvatarURL         string
	Editable          bool
	Titles            []profileTitleOption
	Hits              []store.Hit
	Message           string
	ErrorMessage      string
}

// formatCharacterTitle returns a character's name combined with their equipped title badge.
func formatCharacterTitle(d *data.Data, char *store.Character) (prefix, name, suffix string) {
	name = char.Name
	if char.Title == "" {
		return "", name, ""
	}
	badge := d.Badges[char.Title]
	if badge == nil || badge.Title == "" {
		return "", name, ""
	}
	return "", name, badge.Title
}

// handleProfileGet renders GET /profile/{slug}.
//
// Coffee: apps/website/routes/profile.coffee
func (s *server) handleProfileGet(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return
	}
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}
	slug := r.PathValue("slug")
	isDev := v.Session != nil && v.Session.Developer

	var pv *game.ProfileView
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		pv, err = game.LoadProfileView(tx, s.data, slug, isDev)
		return err
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	now := s.clock().UTC()
	char := pv.Character
	bioHTML, err := RenderMarkdown(char.Bio)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	prefix, name, suffix := formatCharacterTitle(s.data, char)
	avatarURL := char.ImageURL
	if avatarURL == "" {
		avatarURL = "/images/cave_art.jpg"
	}

	var badges []profileBadgeView
	for _, bg := range pv.Badges {
		if b := s.data.Badges[bg.BadgeID]; b != nil {
			badges = append(badges, profileBadgeView{Name: b.Name})
		}
	}

	var titles []profileTitleOption
	for _, b := range pv.Titles {
		titles = append(titles, profileTitleOption{
			Key:      b.ID,
			Label:    char.Name + b.Title,
			Selected: b.ID == char.Title,
		})
	}

	role := ""
	roleCls := ""
	joinedStr := ""
	if pv.Settlement != nil {
		switch {
		case char.SettlementProvisional:
			role = pv.Settlement.ProvisionalTitle
			if role == "" {
				role = "Provisional Member"
			}
			roleCls = "label-warning"
		case pv.IsLeader:
			role = pv.Settlement.LeaderTitle
			if role == "" {
				role = "Leader"
			}
			roleCls = "label-success"
		default:
			role = pv.Settlement.MemberTitle
			if role == "" {
				role = "Member"
			}
			roleCls = "label-default"
		}
		if char.SettlementJoined != nil {
			joinedStr = formatFromNow(*char.SettlementJoined, now)
		}
	}

	vm := profileViewData{
		pageData:          s.basePageData(v),
		Character:         char,
		FullTitleName:     prefix + name + suffix,
		BioHTML:           bioHTML,
		HasBio:            len(char.Bio) > 0,
		Settlement:        pv.Settlement,
		SettlementRole:    role,
		SettlementRoleCls: roleCls,
		SettlementJoined:  joinedStr,
		Badges:            badges,
		Level:             len(pv.Skills) + 1,
		JoinedTooltip:     formatDateTooltip(char.Created),
		JoinedFromNow:     formatFromNow(char.Created, now),
		AliveTooltip:      formatDateTooltip(char.LastRevived),
		AliveFromNow:      formatFromNow(char.LastRevived, now),
		LastActiveTooltip: formatDateTooltip(char.LastAction),
		LastActiveFromNow: formatFromNow(char.LastAction, now),
		PlayedFor:         formatDurationPhrase(char.LastAction.Sub(char.Created)),
		AvatarURL:         avatarURL,
		Editable:          v.Character != nil && v.Character.ID == char.ID,
		Titles:            titles,
		Hits:              pv.Hits,
		Message:           r.URL.Query().Get("msg"),
		ErrorMessage:      r.URL.Query().Get("error"),
	}
	s.templates.renderPage(w, "profile.html", vm)
}

// handleProfilePost saves edits from POST /profile/{slug}.
//
// Coffee: apps/website/routes/profile.coffee
func (s *server) handleProfilePost(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return
	}
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	slug := r.PathValue("slug")
	isDev := v.Session != nil && v.Session.Developer

	var target *store.Character
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		target, err = tx.CharacterBySlug(slug)
		return err
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if !isDev && (v.Character == nil || v.Character.ID != target.ID) {
		http.Error(w, "Unauthorized", http.StatusForbidden)
		return
	}

	req := game.UpdateProfileRequest{BcryptCost: s.bcryptCost}
	if v.Session != nil {
		req.KeepSessionTokenHash = v.Session.TokenHash
	}
	if r.PostForm.Has("bio") {
		val := r.PostForm.Get("bio")
		req.Bio = &val
	}
	if r.PostForm.Has("image_url") {
		val := r.PostForm.Get("image_url")
		req.ImageURL = &val
	}
	if r.PostForm.Has("title") {
		val := r.PostForm.Get("title")
		req.Title = &val
	}
	if r.PostForm.Has("email") {
		val := r.PostForm.Get("email")
		req.Email = &val
	}
	if r.PostForm.Has("password") {
		val := r.PostForm.Get("password")
		req.Password = &val
	}

	err = s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.UpdateProfile(tx, s.data, target.ID, req)
	})
	if err != nil {
		switch {
		case errors.Is(err, game.ErrInvalidEmail):
			http.Redirect(w, r, "/profile/"+target.Slug+"?msg=no_email", http.StatusSeeOther)
			return
		case errors.Is(err, game.ErrEmailTaken):
			http.Redirect(w, r, "/profile/"+target.Slug+"?msg=email_taken", http.StatusSeeOther)
			return
		}
		if msg, isUser := game.AsUserError(err); isUser {
			http.Redirect(w, r, "/profile/"+target.Slug+"?error="+url.QueryEscape(msg), http.StatusSeeOther)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/profile/"+target.Slug, http.StatusSeeOther)
}

type settlementMemberRow struct {
	CharacterID int
	Name        string
	Slug        string
	Provisional bool
	IsLeader    bool
	Votes       int
	RoleLabel   string
	RoleClass   string
	CanVoteFor  bool
	Alt         bool
}

type settlementViewData struct {
	pageData
	Settlement    *store.Settlement
	BioHTML       template.HTML
	HasBio        bool
	RegionName    string
	Founder       *store.Character
	Destroyer     *store.Character
	FoundedDate   string
	DestroyedDate string
	Members       []settlementMemberRow
	IsLeader      bool
	IsMember      bool
	IsProvisional bool
	Editable      bool
	AvatarURL     string
	Messages      []chatMessageView
	ErrorMessage  string
}

// handleSettlementGet renders GET /settlements/{slug}.
//
// Coffee: apps/website/routes/settlement.coffee
func (s *server) handleSettlementGet(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return
	}
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}

	slug := r.PathValue("slug")
	isDev := v.Session != nil && v.Session.Developer
	now := s.clock().UTC()

	var sv *game.SettlementView
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		sv, err = game.LoadSettlementView(tx, s.data, now, slug, isDev)
		return err
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	bioHTML, err := RenderMarkdown(sv.Settlement.Description)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	isLeader := v.Character != nil && sv.Settlement.LeaderID != 0 && v.Character.ID == sv.Settlement.LeaderID
	isMember := false
	isProvisional := false
	yourVoteID := 0
	if v.Character != nil && v.Character.SettlementID == sv.Settlement.ID {
		isMember = true
		isProvisional = v.Character.SettlementProvisional
		for _, m := range sv.Members {
			if m.CharacterID == v.Character.ID {
				yourVoteID = m.VotingForID
				break
			}
		}
	}

	leaderTitle := sv.Settlement.LeaderTitle
	if leaderTitle == "" {
		leaderTitle = "Leader"
	}
	memberTitle := sv.Settlement.MemberTitle
	if memberTitle == "" {
		memberTitle = "Member"
	}
	provisionalTitle := sv.Settlement.ProvisionalTitle
	if provisionalTitle == "" {
		provisionalTitle = "Provisional Member"
	}

	rows := make([]settlementMemberRow, len(sv.Members))
	for i, m := range sv.Members {
		role := memberTitle
		cls := "label-default"
		switch {
		case m.Provisional:
			role = provisionalTitle
			cls = "label-warning"
		case m.IsLeader:
			role = leaderTitle
			cls = "label-success"
		}
		canVote := isMember && !isProvisional && !m.Provisional && m.CharacterID != yourVoteID
		rows[i] = settlementMemberRow{
			CharacterID: m.CharacterID,
			Name:        m.Name,
			Slug:        m.Slug,
			Provisional: m.Provisional,
			IsLeader:    m.IsLeader,
			Votes:       m.Votes,
			RoleLabel:   role,
			RoleClass:   cls,
			CanVoteFor:  canVote,
			Alt:         i%2 == 0,
		}
	}

	viewerID := 0
	if v.Character != nil {
		viewerID = v.Character.ID
	}
	msgs := make([]chatMessageView, len(sv.Messages))
	for i, m := range sv.Messages {
		msgs[i] = buildChatMessageView(s.data, m, viewerID, false, now)
	}

	regionName := ""
	if sv.Region != nil {
		regionName = sv.Region.Name
	}
	destroyedDate := ""
	if sv.Settlement.Destroyed != nil {
		destroyedDate = formatOrdinalDate(*sv.Settlement.Destroyed)
	}
	avatarURL := sv.Settlement.ImageURL
	if avatarURL == "" {
		avatarURL = "/images/p_huts_small.jpg"
	}

	vm := settlementViewData{
		pageData:      s.basePageData(v),
		Settlement:    sv.Settlement,
		BioHTML:       bioHTML,
		HasBio:        len(sv.Settlement.Description) > 0,
		RegionName:    regionName,
		Founder:       sv.Founder,
		Destroyer:     sv.Destroyer,
		FoundedDate:   formatOrdinalDate(sv.Settlement.Founded),
		DestroyedDate: destroyedDate,
		Members:       rows,
		IsLeader:      isLeader,
		IsMember:      isMember,
		IsProvisional: isProvisional,
		Editable:      isLeader,
		AvatarURL:     avatarURL,
		Messages:      msgs,
		ErrorMessage:  r.URL.Query().Get("error"),
	}
	s.templates.renderPage(w, "settlement.html", vm)
}

// handleSettlementPost saves edits from POST /settlements/{slug}.
//
// Coffee: apps/website/routes/settlement.coffee
func (s *server) handleSettlementPost(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return
	}
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	slug := r.PathValue("slug")
	isDev := v.Session != nil && v.Session.Developer

	var st *store.Settlement
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		st, err = tx.SettlementBySlug(slug)
		return err
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	isLeader := v.Character != nil && st.LeaderID != 0 && v.Character.ID == st.LeaderID
	if !isLeader && !isDev {
		http.Error(w, "Unauthorized", http.StatusForbidden)
		return
	}

	req := game.UpdateSettlementProfileRequest{
		Name:             r.FormValue("name"),
		Description:      r.FormValue("description"),
		ImageURL:         r.FormValue("image_url"),
		Motto:            r.FormValue("motto"),
		LeaderTitle:      r.FormValue("leader_title"),
		MemberTitle:      r.FormValue("member_title"),
		ProvisionalTitle: r.FormValue("provisional_title"),
		WebsiteURL:       r.FormValue("website_url"),
		Open:             r.FormValue("open") == "true",
	}

	err = s.store.Update(r.Context(), func(tx *store.Tx) error {
		return game.UpdateSettlementProfile(tx, st.ID, req)
	})
	if err != nil {
		if msg, isUser := game.AsUserError(err); isUser {
			http.Redirect(w, r, "/settlements/"+st.Slug+"?error="+url.QueryEscape(msg), http.StatusSeeOther)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/settlements/"+st.Slug, http.StatusSeeOther)
}

func (s *server) handleSettlementAction(w http.ResponseWriter, r *http.Request, action string) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return
	}
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}
	if v.Character == nil {
		http.Error(w, "Unauthorized", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	slug := r.PathValue("slug")
	targetID, _ := strconv.Atoi(r.FormValue("target_id"))
	now := s.clock().UTC()

	var st *store.Settlement
	err := s.store.Update(r.Context(), func(tx *store.Tx) error {
		var err error
		st, err = tx.SettlementBySlug(slug)
		if err != nil {
			return err
		}
		switch action {
		case "vote":
			return game.VoteForMember(tx, now, s.rng, st.ID, v.Character.ID, targetID)
		case "evict":
			return game.EvictMember(tx, now, s.rng, st.ID, v.Character.ID, targetID)
		case "promote":
			return game.PromoteMember(tx, now, s.rng, st.ID, v.Character.ID, targetID)
		case "leave":
			return game.LeaveSettlement(tx, now, s.rng, st.ID, v.Character.ID)
		default:
			return errors.New("unknown settlement action")
		}
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if msg, isUser := game.AsUserError(err); isUser {
			if msg == "Unauthorized" {
				http.Error(w, "Unauthorized", http.StatusForbidden)
				return
			}
			if st != nil {
				http.Redirect(w, r, "/settlements/"+st.Slug+"?error="+url.QueryEscape(msg), http.StatusSeeOther)
				return
			}
			http.Error(w, msg, http.StatusBadRequest)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/settlements/"+st.Slug, http.StatusSeeOther)
}

func (s *server) handleSettlementVote(w http.ResponseWriter, r *http.Request) {
	s.handleSettlementAction(w, r, "vote")
}

func (s *server) handleSettlementEvict(w http.ResponseWriter, r *http.Request) {
	s.handleSettlementAction(w, r, "evict")
}

func (s *server) handleSettlementPromote(w http.ResponseWriter, r *http.Request) {
	s.handleSettlementAction(w, r, "promote")
}

func (s *server) handleSettlementLeave(w http.ResponseWriter, r *http.Request) {
	s.handleSettlementAction(w, r, "leave")
}
