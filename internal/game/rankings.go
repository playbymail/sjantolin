// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"sort"
	"time"

	"github.com/playbymail/sjantolin/internal/cerrs"
	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

const (
	// ErrInvalidMetric is returned when a ranking metric key is unknown.
	ErrInvalidMetric = cerrs.Error("invalid ranking metric")
	// ErrDeveloperOnly is returned when a non-developer requests a developer-only feature.
	ErrDeveloperOnly = cerrs.Error("developers only")
)

// RankingSpec describes one leaderboard metric.
//
// Coffee: apps/website/routes/rankings.coffee
type RankingSpec struct {
	Key           string
	Type          string // "player" or "settlement"
	Title         string
	Description   string
	Columns       []string
	DeveloperOnly bool
}

// RankingSpecs lists all 14 leaderboard metrics in their display order.
//
// Coffee: apps/website/routes/rankings.coffee
var RankingSpecs = []RankingSpec{
	{Key: "active", DeveloperOnly: true, Type: "player", Title: "Active Players (DEV)", Columns: []string{"Last Active", "Played For"}},
	{Key: "alive", DeveloperOnly: true, Type: "player", Title: "Alive Players (DEV)", Columns: []string{"HP", "AP", "Last Active"}},
	{Key: "inactive", DeveloperOnly: true, Type: "player", Title: "Inactive Players (DEV)", Columns: []string{"Last Active", "Played For"}},
	{Key: "frags", Type: "player", Title: "Frags", Description: "Frags measure not just the number of foes killed, but the quality of one's opponents. New players begin with one frag, and when a character is knocked out, the attacker takes half their frags (rounded up).", Columns: []string{"Frags"}},
	{Key: "kills", Type: "player", Title: "Kills", Columns: []string{"Kills"}},
	{Key: "deaths", Type: "player", Title: "Deaths", Columns: []string{"Deaths"}},
	{Key: "revives", Type: "player", Title: "Revives", Columns: []string{"Revives"}},
	{Key: "younguns", Type: "player", Title: "Newest Players", Columns: []string{"Joined"}},
	{Key: "oldies", Type: "player", Title: "Oldest Players", Columns: []string{"Played Since"}},
	{Key: "survival", Type: "player", Title: "Longest Surviving Players", Columns: []string{"Alive Since"}},
	{Key: "favor", Type: "settlement", Title: "Favored Settlements", Columns: []string{"Favor"}},
	{Key: "oldtowns", Type: "settlement", Title: "Oldest Settlements", Columns: []string{"Region", "Founded"}},
	{Key: "newtowns", Type: "settlement", Title: "Newest Settlements", Columns: []string{"Region", "Founded"}},
	{Key: "bigtowns", Type: "settlement", Title: "Most Populated Settlements", Columns: []string{"Region", "Population"}},
}

// RankingSpecByKey looks up a RankingSpec by metric key.
func RankingSpecByKey(key string) (*RankingSpec, bool) {
	for i := range RankingSpecs {
		if RankingSpecs[i].Key == key {
			return &RankingSpecs[i], true
		}
	}
	return nil, false
}

// RankingPlayerEntry is one player row on a player leaderboard.
type RankingPlayerEntry struct {
	Character  *store.Character
	Settlement *store.Settlement // nil if unaffiliated
}

// RankingSettlementEntry is one settlement row on a settlement leaderboard.
// For the synthetic "Unsettled" row on bigtowns, Settlement is nil and
// SyntheticName is "Unsettled".
type RankingSettlementEntry struct {
	Settlement       *store.Settlement
	SyntheticName    string
	Leader           *store.Character
	RegionName       string
	ActivePopulation int
}

// RankingsView holds the complete state for GET /rankings/{metric}.
//
// Coffee: apps/website/routes/rankings.coffee
type RankingsView struct {
	Spec        RankingSpec
	ActiveCount int
	TotalCount  int
	Players     []RankingPlayerEntry
	Settlements []RankingSettlementEntry
}

// LoadRankings evaluates one of the 14 ranking metrics inside tx.
//
// Coffee: apps/website/routes/rankings.coffee
// Coffee: queries/rankings/active.coffee
// Coffee: queries/rankings/alive.coffee
// Coffee: queries/rankings/inactive.coffee
// Coffee: queries/rankings/frags.coffee
// Coffee: queries/rankings/kills.coffee
// Coffee: queries/rankings/deaths.coffee
// Coffee: queries/rankings/revives.coffee
// Coffee: queries/rankings/younguns.coffee
// Coffee: queries/rankings/oldies.coffee
// Coffee: queries/rankings/survival.coffee
// Coffee: queries/rankings/favor.coffee
// Coffee: queries/rankings/oldtowns.coffee
// Coffee: queries/rankings/newtowns.coffee
// Coffee: queries/rankings/bigtowns.coffee
func LoadRankings(tx *store.Tx, d *data.Data, now time.Time, metric string, isDev bool) (*RankingsView, error) {
	now = now.UTC()
	spec, ok := RankingSpecByKey(metric)
	if !ok {
		return nil, ErrInvalidMetric
	}
	if spec.DeveloperOnly && !isDev {
		return nil, ErrDeveloperOnly
	}

	cutoff := ActivePlayerCutoff(now)
	activeCount, err := tx.CountActivePlayers(cutoff)
	if err != nil {
		return nil, err
	}
	totalCount, err := tx.CountTotalPlayers()
	if err != nil {
		return nil, err
	}

	rv := &RankingsView{
		Spec:        *spec,
		ActiveCount: activeCount,
		TotalCount:  totalCount,
	}

	const topN = 10

	if spec.Type == "player" {
		var chars []*store.Character
		switch metric {
		case "active":
			chars, err = tx.RankActivePlayers(cutoff)
		case "alive":
			chars, err = tx.RankAlivePlayers()
		case "inactive":
			chars, err = tx.RankInactivePlayers(cutoff)
		case "frags":
			chars, err = tx.RankFragsPlayers(cutoff, topN)
		case "kills":
			chars, err = tx.RankKillsPlayers(cutoff, topN)
		case "deaths":
			chars, err = tx.RankDeathsPlayers(cutoff, topN)
		case "revives":
			chars, err = tx.RankRevivesPlayers(cutoff, topN)
		case "younguns":
			chars, err = tx.NewestActivePlayers(cutoff, topN)
		case "oldies":
			chars, err = tx.RankOldiesPlayers(cutoff, topN)
		case "survival":
			chars, err = tx.RankSurvivalPlayers(topN)
		}
		if err != nil {
			return nil, err
		}

		settlementCache := make(map[int]*store.Settlement)
		entries := make([]RankingPlayerEntry, len(chars))
		for i, c := range chars {
			var st *store.Settlement
			if c.SettlementID != 0 {
				cached, found := settlementCache[c.SettlementID]
				if !found {
					s, err := tx.SettlementByID(c.SettlementID)
					if err != nil && !errors.Is(err, store.ErrNotFound) {
						return nil, err
					}
					settlementCache[c.SettlementID] = s
					cached = s
				}
				st = cached
			}
			entries[i] = RankingPlayerEntry{Character: c, Settlement: st}
		}
		rv.Players = entries
		return rv, nil
	}

	var settlements []*store.Settlement
	switch metric {
	case "favor":
		settlements, err = tx.RankFavorSettlements(topN)
	case "oldtowns":
		settlements, err = tx.RankOldestSettlements(topN)
	case "newtowns":
		settlements, err = tx.RankNewestSettlements(topN)
	case "bigtowns":
		settlements, err = tx.RankBigtownSettlements(topN)
	}
	if err != nil {
		return nil, err
	}

	leaderCache := make(map[int]*store.Character)
	entries := make([]RankingSettlementEntry, 0, len(settlements)+1)
	for _, s := range settlements {
		var leader *store.Character
		if s.LeaderID != 0 {
			cached, found := leaderCache[s.LeaderID]
			if !found {
				c, err := tx.CharacterByID(s.LeaderID)
				if err != nil && !errors.Is(err, store.ErrNotFound) {
					return nil, err
				}
				leaderCache[s.LeaderID] = c
				cached = c
			}
			leader = cached
		}
		regionName := ""
		if s.Region != "" {
			if reg := d.Regions[s.Region]; reg != nil {
				regionName = reg.Name
			}
		}
		pop := 0
		if metric == "bigtowns" {
			members, err := tx.SettlementMembers(s.ID)
			if err != nil {
				return nil, err
			}
			activeChars, err := tx.ActiveSettlementMembers(s.ID, cutoff)
			if err != nil {
				return nil, err
			}
			activeSet := make(map[int]bool, len(activeChars))
			for _, ac := range activeChars {
				activeSet[ac.ID] = true
			}
			for _, m := range members {
				if m.CharacterID == s.LeaderID || activeSet[m.CharacterID] {
					pop++
				}
			}
		}
		entries = append(entries, RankingSettlementEntry{
			Settlement:       s,
			Leader:           leader,
			RegionName:       regionName,
			ActivePopulation: pop,
		})
	}

	if metric == "bigtowns" {
		sort.SliceStable(entries, func(i, j int) bool {
			return entries[i].ActivePopulation > entries[j].ActivePopulation
		})
		uninc, err := tx.CountActiveUnincorporatedPlayers(cutoff)
		if err != nil {
			return nil, err
		}
		entries = append(entries, RankingSettlementEntry{
			SyntheticName:    "Unsettled",
			ActivePopulation: uninc,
		})
	}

	rv.Settlements = entries
	return rv, nil
}
