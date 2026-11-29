// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

// Coord is a 2D map coordinate.
type Coord struct {
	X int
	Y int
}

// CoordsInCircleAround returns all integer coordinates within Euclidean radius
// of center (inclusive: dx*dx + dy*dy <= radius*radius).
//
// Coffee: queries/coords_in_circle_around.coffee
func CoordsInCircleAround(center Coord, radius int) []Coord {
	if radius < 0 {
		return nil
	}
	r2 := radius * radius
	var out []Coord
	for x := center.X - radius; x <= center.X+radius; x++ {
		dx := x - center.X
		for y := center.Y - radius; y <= center.Y+radius; y++ {
			dy := y - center.Y
			if dx*dx+dy*dy <= r2 {
				out = append(out, Coord{X: x, Y: y})
			}
		}
	}
	return out
}
