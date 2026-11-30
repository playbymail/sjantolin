// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"strings"
	"testing"
)

const fuzzPlayPrelude = `{"do":"paint","terrain":"grassland_1","region":"westwood","x":0,"y":0,"w":6,"h":6}
{"do":"signup","name":"Alice","password":"secret12"}
{"do":"signup","name":"Bram","password":"secret12"}
`

func FuzzPlay(f *testing.F) {
	for _, s := range []string{
		`{"do":"act","as":"Alice","action":"search","times":3}`,
		`{"do":"walk","as":"Alice","x":3,"y":3}`,
		`{"do":"dev","task":"give_item","as":"Alice","item":"hoe","count":-5}`,
		`{"do":"act","as":"Alice","action":"attack_player","target":{"user":"Bram"}}`,
		`{"do":"wait","for":"-24h"}`,
		`{"do":"tick","group":"day","times":2}`,
		`{"do":"assert_player","as":"Alice","hp":50}`,
		`{"do":"forage","as":"Alice","until_has":{"stick":1}}`,
		`{"do":"hunt","as":"Bram","creature":"deer"}`,
		`{"do":"settle","as":"Alice","name":"Oak"}`,
		`{"do":"act","as":"Alice","action":"move","x":1,"y":1,"z":1}`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, script string) {
		if len(script) > 2000 || strings.Contains(script, `"bootstrap"`) {
			return // bootstrap loads the full 4,466-tile map; too slow per input
		}
		var out, errOut bytes.Buffer
		_ = play(t.Context(), []string{"-db", ":memory:", "-seed", "7", "-now", "2026-06-15T12:00:00Z", "-keep-going"},
			strings.NewReader(fuzzPlayPrelude+script+"\n"), &out, &errOut)
	})
}
