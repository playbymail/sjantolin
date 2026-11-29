// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game_test

import (
	"strings"
	"testing"

	"github.com/playbymail/sjantolin/internal/game"
)

// Ported directly from test/coords_in_circle_around.coffee.
func TestCoordsInCircleAround(t *testing.T) {
	const radius1 = "_X_\nXXX\n_X_"
	const radius2 = "__X__\n_XXX_\nXXXXX\n_XXX_\n__X__"
	const radius3 = "___X___\n_XXXXX_\n_XXXXX_\nXXXXXXX\n_XXXXX_\n_XXXXX_\n___X___"
	const radius5 = "_____X_____\n__XXXXXXX__\n_XXXXXXXXX_\n_XXXXXXXXX_\n_XXXXXXXXX_\nXXXXXXXXXXX\n_XXXXXXXXX_\n_XXXXXXXXX_\n_XXXXXXXXX_\n__XXXXXXX__\n_____X_____"

	visualize := func(center game.Coord, radius int) string {
		coords := game.CoordsInCircleAround(center, radius)
		set := make(map[game.Coord]bool, len(coords))
		for _, c := range coords {
			set[c] = true
		}
		var lines []string
		for y := center.Y - radius; y <= center.Y+radius; y++ {
			var b strings.Builder
			for x := center.X - radius; x <= center.X+radius; x++ {
				if set[game.Coord{X: x, Y: y}] {
					b.WriteByte('X')
				} else {
					b.WriteByte('_')
				}
			}
			lines = append(lines, b.String())
		}
		return strings.Join(lines, "\n")
	}

	for _, tc := range []struct {
		name   string
		center game.Coord
		radius int
		want   string
	}{
		{"radius 1", game.Coord{X: 0, Y: 0}, 1, radius1},
		{"radius 1 offset", game.Coord{X: 5000, Y: -2000}, 1, radius1},
		{"radius 2", game.Coord{X: 0, Y: 0}, 2, radius2},
		{"radius 3", game.Coord{X: 0, Y: 0}, 3, radius3},
		{"radius 5", game.Coord{X: 0, Y: 0}, 5, radius5},
		{"radius 5 offset", game.Coord{X: -1733, Y: 15541}, 5, radius5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := visualize(tc.center, tc.radius); got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}
