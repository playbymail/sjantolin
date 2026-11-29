// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package data

// buildBadges returns all character badges.
// Coffee: data/badges/*.coffee
func buildBadges() map[string]*Badge {
	return map[string]*Badge{
		"beta_tester": {
			ID:    "beta_tester",
			Name:  "Beta Tester",
			Title: " of the Vanguard",
		},
		"bug_hunter": {
			ID:    "bug_hunter",
			Name:  "Bug Hunter",
			Title: " the Immaculate",
		},
		"developer": {
			ID:    "developer",
			Name:  "Developer",
			Title: ", the Worldbuilder",
		},
		"tuskbreaker": {
			ID:    "tuskbreaker",
			Name:  "Tuskbreaker",
			Title: " Tuskbreaker",
		},
	}
}
