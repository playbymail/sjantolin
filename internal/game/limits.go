// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import "unicode/utf8"

// Limits on free text that players store and show to other players.
// Lengths count characters (runes), not bytes, so they match the HTML
// maxlength attributes on the forms that submit them.
//
// The CoffeeScript original enforced chat and writing lengths only in the
// browser (maxlength on the form inputs) and bios and settlement descriptions
// not at all, so one request could store megabytes of text that every
// recipient's page then rendered. See PORTING.md section 7.
const (
	// MaxChatLength is the longest chat line, including any /volume and
	// @name prefix, as typed in the chat box.
	MaxChatLength = 255
	// MaxWritingLength is the longest message scratched onto a building.
	MaxWritingLength = 32
	// MaxBioLength is the longest character bio.
	MaxBioLength = 2000
	// MaxSettlementDescriptionLength is the longest settlement description.
	MaxSettlementDescriptionLength = 4000
)

// tooLong reports whether s has more than max characters.
func tooLong(s string, max int) bool {
	// A string of at most max bytes has at most max runes; skip the count.
	return len(s) > max && utf8.RuneCountInString(s) > max
}
