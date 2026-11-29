// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game_test

import (
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
)

func TestCalendar(t *testing.T) {
	// 2009-03-16 00:00:00 UTC is the origin: ms=0 -> realLifeDays=0 -> year 0, Early Spring.
	origin := time.Date(2009, time.March, 16, 0, 0, 0, 0, time.UTC)
	got := game.Calendar(origin)
	if got.Year != 0 || got.Month != "Early" || got.Season != data.Spring {
		t.Fatalf("Calendar(origin) = %+v, want Year=0 Early Spring", got)
	}
	if got.String() != "0, Early Spring" {
		t.Errorf("String() = %q, want %q", got.String(), "0, Early Spring")
	}

	// Walk all 12 days of one game year starting 1 second after origin (realLifeDays = 1..12).
	wantSeq := []struct {
		year   int
		month  string
		season data.Season
	}{
		{0, "Mid", data.Spring},
		{0, "Late", data.Spring},
		{0, "Early", data.Summer},
		{0, "Mid", data.Summer},
		{0, "Late", data.Summer},
		{0, "Early", data.Autumn},
		{0, "Mid", data.Autumn},
		{0, "Late", data.Autumn},
		{0, "Early", data.Winter},
		{0, "Mid", data.Winter},
		{0, "Late", data.Winter},
		{1, "Early", data.Spring},
	}
	for i, want := range wantSeq {
		instant := origin.Add(time.Duration(i)*24*time.Hour + time.Second)
		gt := game.Calendar(instant)
		if gt.Year != want.year || gt.Month != want.month || gt.Season != want.season {
			t.Errorf("day +%d: got (%d, %s %s), want (%d, %s %s)",
				i, gt.Year, gt.Month, gt.Season, want.year, want.month, want.season)
		}
	}
}

func TestForcedSeasonClock(t *testing.T) {
	for _, tc := range []struct {
		env  string
		want data.Season
	}{
		{"SPRING", data.Spring},
		{"SUMMER", data.Summer},
		{"AUTUMN", data.Autumn},
		{"WINTER", data.Winter},
	} {
		clk := game.ForcedSeasonClock(tc.env)
		if got := game.Calendar(clk()).Season; got != tc.want {
			t.Errorf("ForcedSeasonClock(%q) -> %s, want %s", tc.env, got, tc.want)
		}
	}
}
