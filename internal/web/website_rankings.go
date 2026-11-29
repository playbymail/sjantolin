// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

type rankingNavItem struct {
	Key    string
	Title  string
	Active bool
}

type rankingRowView struct {
	Rank int

	// Player fields (when Type == "player")
	Prefix          string
	Name            string
	Suffix          string
	Slug            string
	SettlementSlug  string
	SettlementName  string
	Recovering      bool
	Dazed           bool
	Banned          bool

	// Settlement fields (when Type == "settlement")
	LeaderSlug string
	LeaderName string
	Destroyed  bool
	Open       bool

	Cells []string
}

type rankingsViewData struct {
	pageData
	ActiveCount int
	TotalCount  int
	Nav         []rankingNavItem
	Spec        game.RankingSpec
	ColSpan     int
	Rows        []rankingRowView
}

// handleRankingsRedirect redirects /rankings to /rankings/frags.
//
// Coffee: apps/website/routes/rankings.coffee
func (s *server) handleRankingsRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/rankings/frags", http.StatusSeeOther)
}

// handleRankings renders GET /rankings/{metric}.
//
// Coffee: apps/website/routes/rankings.coffee
func (s *server) handleRankings(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return
	}
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}

	metric := r.PathValue("metric")
	isDev := v.Session != nil && v.Session.Developer
	now := s.clock().UTC()

	var rv *game.RankingsView
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		rv, err = game.LoadRankings(tx, s.data, now, metric, isDev)
		return err
	})
	if err != nil {
		if errors.Is(err, game.ErrInvalidMetric) {
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, game.ErrDeveloperOnly) {
			http.Error(w, "Developers Only", http.StatusForbidden)
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	var nav []rankingNavItem
	for _, spec := range game.RankingSpecs {
		if spec.DeveloperOnly && !isDev {
			continue
		}
		nav = append(nav, rankingNavItem{
			Key:    spec.Key,
			Title:  spec.Title,
			Active: spec.Key == rv.Spec.Key,
		})
	}

	var rows []rankingRowView
	if rv.Spec.Type == "player" {
		rows = make([]rankingRowView, len(rv.Players))
		for i, p := range rv.Players {
			c := p.Character
			prefix, name, suffix := formatCharacterTitle(s.data, c)
			row := rankingRowView{
				Rank:       i + 1,
				Prefix:     prefix,
				Name:       name,
				Suffix:     suffix,
				Slug:       c.Slug,
				Recovering: c.RevivableHP != nil,
				Dazed:      c.HP <= 0 && c.RevivableHP == nil,
				Banned:     c.Banned,
			}
			if p.Settlement != nil {
				row.SettlementSlug = p.Settlement.Slug
				row.SettlementName = p.Settlement.Name
			}
			switch rv.Spec.Key {
			case "active", "inactive":
				row.Cells = []string{
					formatFromNow(c.LastAction, now),
					formatDurationPhrase(c.LastAction.Sub(c.Created)),
				}
			case "alive":
				row.Cells = []string{
					strconv.Itoa(c.HP),
					formatRounded(c.AP()),
					formatFromNow(c.LastAction, now),
				}
			case "frags":
				row.Cells = []string{strconv.Itoa(c.Frags)}
			case "kills":
				row.Cells = []string{strconv.Itoa(c.Kills)}
			case "deaths":
				row.Cells = []string{strconv.Itoa(c.Deaths)}
			case "revives":
				row.Cells = []string{strconv.Itoa(c.Revives)}
			case "younguns", "oldies":
				row.Cells = []string{formatFromNow(c.Created, now)}
			case "survival":
				row.Cells = []string{formatFromNow(c.LastRevived, now)}
			}
			rows[i] = row
		}
	} else {
		rows = make([]rankingRowView, len(rv.Settlements))
		for i, st := range rv.Settlements {
			row := rankingRowView{Rank: i + 1}
			if st.Settlement != nil {
				row.Name = st.Settlement.Name
				row.Slug = st.Settlement.Slug
				row.Destroyed = st.Settlement.Destroyed != nil
				row.Open = st.Settlement.Open
				if st.Leader != nil {
					row.LeaderSlug = st.Leader.Slug
					row.LeaderName = st.Leader.Name
				}
			} else {
				row.Name = st.SyntheticName
			}
			switch rv.Spec.Key {
			case "favor":
				row.Cells = []string{strconv.Itoa(st.Settlement.Favor)}
			case "oldtowns", "newtowns":
				row.Cells = []string{st.RegionName, formatFromNow(st.Settlement.Founded, now)}
			case "bigtowns":
				row.Cells = []string{st.RegionName, strconv.Itoa(st.ActivePopulation)}
			}
			rows[i] = row
		}
	}

	vm := rankingsViewData{
		pageData:    s.basePageData(v),
		ActiveCount: rv.ActiveCount,
		TotalCount:  rv.TotalCount,
		Nav:         nav,
		Spec:        rv.Spec,
		ColSpan:     1 + len(rv.Spec.Columns),
		Rows:        rows,
	}
	s.templates.renderPage(w, "rankings.html", vm)
}

type ipHitRow struct {
	Date   string
	Slug   string
	Name   string
	Banned bool
	Hits   int
}

type ipViewData struct {
	pageData
	IP   string
	Rows []ipHitRow
}

// handleIP renders GET /ip/{ip} for developer IP audit logs.
//
// Coffee: apps/website/routes/ip.coffee
func (s *server) handleIP(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "database not configured", http.StatusServiceUnavailable)
		return
	}
	v, ok := s.loadAndTrack(w, r)
	if !ok {
		return
	}
	if v.Session == nil || !v.Session.Developer {
		http.Error(w, "Developers Only", http.StatusForbidden)
		return
	}

	ip := r.PathValue("ip")
	var hits []store.Hit
	chars := make(map[int]*store.Character)
	err := s.store.View(r.Context(), func(tx *store.Tx) error {
		var err error
		hits, err = tx.HitsByIP(ip)
		if err != nil {
			return err
		}
		for _, h := range hits {
			if h.CharacterID == 0 {
				continue
			}
			if _, seen := chars[h.CharacterID]; seen {
				continue
			}
			c, err := tx.CharacterByID(h.CharacterID)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					chars[h.CharacterID] = nil
					continue
				}
				return err
			}
			chars[h.CharacterID] = c
		}
		return nil
	})
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	rows := make([]ipHitRow, len(hits))
	for i, h := range hits {
		row := ipHitRow{
			Date: h.DateKey,
			Hits: h.Hits,
		}
		if c := chars[h.CharacterID]; c != nil {
			row.Slug = c.Slug
			row.Name = c.Name
			row.Banned = c.Banned
		}
		rows[i] = row
	}

	s.templates.renderPage(w, "ip.html", ipViewData{
		pageData: s.basePageData(v),
		IP:       ip,
		Rows:     rows,
	})
}
