// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package game holds Sjantolin's game rules, calendar, RNG, commands,
// actions, and ticks. It never imports net/http or writes SQL strings.
package game

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
)

// calendarOrigin is 2009-03-16 00:00:00 UTC (the launch date of Shintolin).
// Coffee: time.js
var calendarOrigin = time.Date(2009, time.March, 16, 0, 0, 0, 0, time.UTC)

const msInADay = 1000 * 60 * 60 * 24

// GameTime is the in-game date derived from a UTC wall-clock instant.
// Coffee: time.js
type GameTime struct {
	Now    time.Time
	Year   int
	Month  string // "Early", "Mid", "Late"
	Season data.Season
}

// String formats GameTime as "<Year>, <Month> <Season>", matching time.js calculateDate.
func (g GameTime) String() string {
	return fmt.Sprintf("%d, %s %s", g.Year, g.Month, g.Season)
}

// Calendar computes the in-game year, month phase, and season for now.
// Every 12 real-life days is one in-game year: 3 days per season, 1 day per
// Early/Mid/Late month.
//
// Coffee: time.js
func Calendar(now time.Time) GameTime {
	now = now.UTC()
	ms := float64(now.UnixMilli() - calendarOrigin.UnixMilli())
	realLifeDays := math.Ceil(ms / msInADay)
	yearExact := realLifeDays / 12.0
	yearFloor := math.Floor(yearExact)
	monthIdx := int(math.Floor((yearExact - yearFloor) * 12.0))
	if monthIdx < 0 {
		monthIdx = 0
	}
	if monthIdx > 11 {
		monthIdx = 11
	}

	var month string
	switch monthIdx % 3 {
	case 0:
		month = "Early"
	case 1:
		month = "Mid"
	default:
		month = "Late"
	}

	var season data.Season
	switch monthIdx / 3 {
	case 0:
		season = data.Spring
	case 1:
		season = data.Summer
	case 2:
		season = data.Autumn
	default:
		season = data.Winter
	}

	return GameTime{
		Now:    now,
		Year:   int(yearFloor),
		Month:  month,
		Season: season,
	}
}

// ForcedSeasonClock returns a clock function pinned to the fixed date used by
// config.coffee when SJANTOLIN_FORCE_SEASON (FORCE_SEASON) is set, or time.Now
// if forceSeason is empty/unrecognized.
//
// Coffee: config.coffee
func ForcedSeasonClock(forceSeason string) func() time.Time {
	var fixed time.Time
	switch strings.ToUpper(strings.TrimSpace(forceSeason)) {
	case "SPRING":
		fixed = time.Date(2013, time.January, 6, 12, 0, 0, 0, time.UTC)
	case "SUMMER":
		fixed = time.Date(2013, time.January, 9, 12, 0, 0, 0, time.UTC)
	case "AUTUMN":
		fixed = time.Date(2013, time.January, 12, 12, 0, 0, 0, time.UTC)
	case "WINTER":
		fixed = time.Date(2013, time.January, 15, 12, 0, 0, 0, time.UTC)
	default:
		return func() time.Time { return time.Now().UTC() }
	}
	return func() time.Time { return fixed }
}
