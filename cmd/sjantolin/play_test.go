// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

// playScript runs a JSONL script through the play subcommand and decodes every output line.
func playScript(t *testing.T, script string, args ...string) ([]playResult, string, error) {
	t.Helper()
	old := stdin
	stdin = strings.NewReader(script)
	defer func() { stdin = old }()

	var stdout bytes.Buffer
	full := append([]string{"-env", "test", "play"}, args...)
	err := run(t.Context(), full, &stdout, io.Discard)

	var results []playResult
	for line := range strings.Lines(stdout.String()) {
		var res playResult
		if err := json.Unmarshal([]byte(line), &res, json.RejectUnknownMembers(true)); err != nil {
			t.Fatalf("output line %q: %v", line, err)
		}
		results = append(results, res)
	}
	return results, stdout.String(), err
}

var fixedPlayFlags = []string{"-db", store.Memory, "-seed", "7", "-now", "2013-01-06T12:00:00Z"}

const playWorld = `
# a forest to stand in
{"do":"paint","terrain":"forest_3","region":"westwood","x":-10,"y":-10,"w":21,"h":21}
{"do":"signup","name":"Alice","password":"secret12"}
{"do":"signup","name":"Bram"}
`

func TestPlay(t *testing.T) {
	script := playWorld + `
{"do":"look","as":"Alice"}
{"do":"login","email":"alice@example.com","password":"secret12"}
{"do":"login","email":"alice@example.com","password":"wrong","expect_error":"bad_pw"}
{"do":"act","as":"Alice","action":"move","x":1,"y":-1}
{"do":"act","as":"Alice","action":"say","text":"hello <b>","option":"shout"}
{"do":"act","as":"Alice","action":"drop","item":"ocarina","count":1}
{"do":"admin","task":"grant-ap","players":["Alice","Bram"]}
{"do":"tick","group":"ap"}
{"do":"wait","for":"90m"}
{"do":"look","as":"Alice"}
{"do":"skill","as":"Alice","buy":"construction"}
{"do":"vote","as":"Alice","candidate":"Bram"}
{"do":"act","as":"Alice","action":"give_player","item":"ocarina","count":1,"target":{"user":"Bram"}}
{"do":"profile","as":"Alice","bio":"Explorer."}
{"do":"assert_player","as":"Alice","hp":50,"level":1}
`
	rs, out, err := playScript(t, script, fixedPlayFlags...)
	if err != nil {
		t.Fatalf("play: %v\n%s", err, out)
	}
	if len(rs) != 18 {
		t.Fatalf("%d results, want 18\n%s", len(rs), out)
	}
	start := time.Date(2013, 1, 6, 12, 0, 0, 0, time.UTC)
	for i, r := range rs {
		if !r.OK || r.Error != "" {
			t.Errorf("result %d: %+v", i, r)
		}
	}

	paint, alice, bram, look := rs[0], rs[1], rs[2], rs[3]
	if paint.Line != 3 || paint.Do != "paint" || paint.Tiles != 21*21 || !paint.Now.Equal(start) {
		t.Errorf("paint = %+v", paint)
	}
	if p := alice.Player; p == nil || p.ID != 1 || p.Name != "Alice" || p.HP != 50 || p.AP != 100 ||
		p.Inventory["ocarina"] != 1 || p.Weight != 1 || p.Skills == nil {
		t.Errorf("signup Alice = %+v", alice.Player)
	}
	if bram.Player == nil || bram.Player.ID != 2 {
		t.Errorf("signup Bram = %+v", bram.Player)
	}
	if sc := look.Scene; sc == nil || sc.Terrain != "forest_3" || sc.Region != "The Westwood" ||
		!strings.HasPrefix(sc.Description, "You are in a forest.") || !slices.Contains(sc.Actions, "search") ||
		sc.Building != "" {
		t.Errorf("scene = %+v", look.Scene)
	}

	// Wrong password caught by expect_error.
	if rs[5].Outcome != "bad_pw" {
		t.Errorf("bad login outcome = %q, want bad_pw", rs[5].Outcome)
	}

	move := rs[6]
	if move.Outcome != "You head Northeast." || move.Player.X != alice.Player.X+1 || move.Player.Y != alice.Player.Y-1 ||
		move.Player.AP >= 100 {
		t.Errorf("move = %q, %+v", move.Outcome, move.Player)
	}

	// Say escapes HTML in HTML field and unescapes in Outcome.
	say := rs[7]
	if !strings.Contains(say.Outcome, `You shout, "hello <b>".`) || !strings.Contains(say.HTML, "hello &lt;b&gt;") {
		t.Errorf("say = %q, %q", say.Outcome, say.HTML)
	}

	if drop := rs[8]; drop.Player.Inventory["ocarina"] != 0 || drop.Player.Weight != 0 {
		t.Errorf("drop = %q, %+v", drop.Outcome, drop.Player)
	}
	if admin := rs[9]; len(admin.Changed) != 2 || admin.Changed[0] != "Alice has 100 AP" {
		t.Errorf("admin = %+v", admin.Changed)
	}
	if wait := rs[11]; !wait.Now.Equal(start.Add(90 * time.Minute)) {
		t.Errorf("wait now = %v", wait.Now)
	}

	// Game rule refusals return ok:true with refusal message in Outcome.
	if got := rs[13].Outcome; !strings.Contains(got, "sufficient Crafter xp") {
		t.Errorf("skill refusal = %q", got)
	}
	if got := rs[14].Outcome; got == "" {
		t.Errorf("vote refusal was empty")
	}
	if got := rs[15].Outcome; got == "" {
		t.Errorf("give refusal was empty")
	}

	// Determinism: identical seed and clock produce byte-for-byte identical JSONL.
	_, again, err := playScript(t, script, fixedPlayFlags...)
	if err != nil || again != out {
		t.Errorf("second run differs (%v):\n%s\n%s", err, out, again)
	}
}

func TestPlayFiles(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "game.db")
	one, two := filepath.Join(dir, "one.jsonl"), filepath.Join(dir, "two.jsonl")
	if err := os.WriteFile(one, []byte(playWorld), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(two, []byte(`{"do":"act","as":"Bram","action":"search"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rs, out, err := playScript(t, "", "-db", db, one, two)
	if err != nil || len(rs) != 4 {
		t.Fatalf("play: %v\n%s", err, out)
	}
	// Lines count sequentially across files.
	if rs[3].Line != 6 || rs[3].Player.Name != "Bram" || rs[3].Player.AP != 99 {
		t.Errorf("search = %+v", rs[3])
	}
	// Real clock is used when -now is omitted.
	if d := time.Since(rs[3].Now); d < 0 || d > time.Minute {
		t.Errorf("now = %v", rs[3].Now)
	}

	// Stdin via "-" against the persisted DB.
	rs, out, err = playScript(t, `{"do":"look","as":"Bram"}`, "-db", db, "-")
	if err != nil || len(rs) != 1 || rs[0].Player.AP != 99 {
		t.Fatalf("second run: %v\n%s", err, out)
	}

	if _, _, err := playScript(t, "", "-db", db, filepath.Join(dir, "missing.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing script err = %v, want os.ErrNotExist", err)
	}
}

func TestPlayErrors(t *testing.T) {
	for _, tc := range []struct{ name, command, want string }{
		{"not JSON", `look Alice`, "invalid character"},
		{"no do", `{"as":"Alice"}`, `do ""`},
		{"unknown do", `{"do":"dance"}`, `do "dance"`},
		{"unknown member", `{"do":"look","as":"Alice","speed":3}`, `"speed"`},
		{"cross-command member", `{"do":"look","as":"Alice","action":"search"}`, `"action"`},
		{"wrong type", `{"do":"act","as":"Alice","action":"move","x":"1"}`, "bad command"},
		{"no player", `{"do":"look"}`, `"as" names no player`},
		{"unknown player", `{"do":"look","as":"Zog"}`, `player "Zog"`},
		{"unknown action", `{"do":"act","as":"Alice","action":"fly"}`, `action "fly"`},
		{"unknown item", `{"do":"act","as":"Alice","action":"drop","item":"gold"}`, `item "gold"`},
		{"unknown building", `{"do":"act","as":"Alice","action":"build","building":"castle"}`, `building "castle"`},
		{"two targets", `{"do":"act","as":"Alice","action":"attack_player","target":{"user":"Bram","creature":1}}`, "target: want one"},
		{"empty target", `{"do":"act","as":"Alice","action":"attack_player","target":{}}`, "target: want one"},
		{"unknown target", `{"do":"act","as":"Alice","action":"give_player","item":"ocarina","count":1,"target":{"user":"Zog"}}`, `target "Zog"`},
		{"email taken", `{"do":"signup","name":"Alice"}`, "email_taken"},
		{"name taken", `{"do":"signup","name":"Alice","email":"alice2@example.com"}`, "name_taken"},
		{"short name", `{"do":"signup","name":"Al"}`, "too_short"},
		{"unknown settlement", `{"do":"signup","name":"Zara","settlement":"Nowhere"}`, `settlement "Nowhere"`},
		{"buy and sell", `{"do":"skill","as":"Alice","buy":"construction","sell":"construction"}`, "one of buy and sell"},
		{"neither skill", `{"do":"skill","as":"Alice"}`, "one of buy and sell"},
		{"unknown skill", `{"do":"skill","as":"Alice","buy":"flying"}`, `skill "flying"`},
		{"unknown candidate", `{"do":"vote","as":"Alice","candidate":"Zog"}`, `candidate "Zog"`},
		{"unknown tick group", `{"do":"tick","group":"week"}`, "unknown tick group"},
		{"unknown admin task", `{"do":"admin","task":"fly","players":["Alice"]}`, "unknown admin task"},
		{"no admin players", `{"do":"admin","task":"grant-ap","players":[]}`, "no players named"},
		{"unknown dev task", `{"do":"dev","task":"fly","as":"Alice"}`, "unknown dev task"},
		{"unknown terrain", `{"do":"paint","terrain":"lava","region":"westwood","x":0,"y":0}`, `terrain "lava"`},
		{"unknown region", `{"do":"paint","terrain":"forest_3","region":"mordor","x":0,"y":0}`, `region "mordor"`},
		{"too much paint", `{"do":"paint","terrain":"forest_3","region":"westwood","x":0,"y":0,"w":101,"h":100}`, "tiles"},
		{"negative paint", `{"do":"paint","terrain":"forest_3","region":"westwood","x":0,"y":0,"w":-1}`, "tiles"},
		{"bad wait", `{"do":"wait","for":"soon"}`, "duration"},
		{"backwards wait", `{"do":"wait","for":"-1h"}`, "duration"},
		{"wait both", `{"do":"wait","for":"1h","until":"Spring"}`, "one of for and until"},
		{"wait neither", `{"do":"wait"}`, "one of for and until"},
		{"wait bad season", `{"do":"wait","until":"Monsoon"}`, "want a season"},
		{"expect_error untriggered", `{"do":"look","as":"Alice","expect_error":"boom"}`, "expected error"},
		{"assert_player fail", `{"do":"assert_player","as":"Alice","hp":1}`, "not as expected"},
		{"assert_tile fail", `{"do":"assert_tile","x":0,"y":0,"building":"hut"}`, "not as expected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := playWorld + tc.command + "\n" + `{"do":"look","as":"Alice"}`
			rs, out, err := playScript(t, script, fixedPlayFlags...)
			if !errors.Is(err, ErrPlayFailed) {
				t.Fatalf("err = %v\n%s", err, out)
			}
			if len(rs) != 4 {
				t.Fatalf("%d results, want 4\n%s", len(rs), out)
			}
			bad := rs[3]
			if bad.OK || !strings.Contains(bad.Error, tc.want) || bad.Line != 6 {
				t.Errorf("result = %+v, want error containing %q", bad, tc.want)
			}
			if bad.Player != nil || bad.Scene != nil || bad.Outcome != "" || bad.Changed != nil {
				t.Errorf("failed command reported extra fields: %+v", bad)
			}
		})
	}

	t.Run("keep going rolls back failed transaction", func(t *testing.T) {
		script := playWorld + `
{"do":"act","as":"Alice","action":"search"}
{"do":"admin","task":"grant-ap","players":["Alice","Zog"]}
{"do":"look","as":"Alice"}
{"do":"dance"}
`
		rs, out, err := playScript(t, script, append([]string{"-keep-going"}, fixedPlayFlags...)...)
		if !errors.Is(err, ErrPlayFailed) || len(rs) != 7 {
			t.Fatalf("err = %v\n%s", err, out)
		}
		if !rs[3].OK || rs[4].OK || !rs[5].OK || rs[6].OK {
			t.Errorf("ok flags = %v %v %v %v", rs[3].OK, rs[4].OK, rs[5].OK, rs[6].OK)
		}
		if rs[5].Player.AP != 99 {
			t.Errorf("Alice AP = %v after rolled-back admin grant, want 99", rs[5].Player.AP)
		}
	})

	t.Run("no-cheats rejects dev commands", func(t *testing.T) {
		script := playWorld + `{"do":"dev","task":"give_item","as":"Alice","item":"stone","count":5}`
		rs, out, err := playScript(t, script, append([]string{"-no-cheats"}, fixedPlayFlags...)...)
		if !errors.Is(err, ErrPlayFailed) || len(rs) != 4 {
			t.Fatalf("err = %v\n%s", err, out)
		}
		if !strings.Contains(rs[3].Error, "dev cheats disabled") {
			t.Errorf("error = %q, want dev cheats disabled", rs[3].Error)
		}
	})

	t.Run("flags", func(t *testing.T) {
		if _, _, err := playScript(t, "", "-db", store.Memory, "-now", "noon"); err == nil {
			t.Error("-now noon succeeded")
		}
		if _, _, err := playScript(t, "", "-db", store.Memory, "-bogus", "1"); err == nil {
			t.Error("-bogus flag succeeded")
		}
	})
}

func TestPlayMany(t *testing.T) {
	world := `
{"do":"paint","terrain":"grassland_1","region":"westwood","x":-20,"y":-20,"w":41,"h":41}
{"do":"paint","terrain":"forest_3","region":"westwood","x":-20,"y":-20,"w":41,"h":6}
{"do":"paint","terrain":"cliff_face_low","region":"westwood","x":-20,"y":-14,"w":35,"h":1}
{"do":"paint","terrain":"lake_deep","region":"westwood","x":14,"y":-19,"w":7,"h":1}
{"do":"signup","name":"Alice","password":"secret12"}
{"do":"dev","task":"teleport","as":"Alice","x":-18,"y":-10}
`
	script := world + `
{"do":"walk","as":"Alice","x":-18,"y":-17}
{"do":"walk","as":"Alice","x":-18,"y":-17}
{"do":"admin","task":"grant-ap","players":["Alice"]}
{"do":"act","as":"Alice","action":"search","times":3}
{"do":"act","as":"Alice","action":"search","until":"find a"}
{"do":"forage","as":"Alice","until_has":{"stick":3},"drop":["bark","chestnut","staff"]}
{"do":"wait","until":"Spring"}
{"do":"wait","until":"Summer"}
{"do":"wait","until":"Winter"}
{"do":"look","as":"Alice","expect":"forest"}
`
	rs, out, err := playScript(t, script, fixedPlayFlags...)
	if err != nil {
		t.Fatalf("play: %v\n%s", err, out)
	}
	rs = rs[6:]
	// The cliff runs across x=-20..14, so walk must detour east around x=15.
	if w := rs[0]; w.Player.X != -18 || w.Player.Y != -17 || w.Times < 50 {
		t.Errorf("walk = %d steps to %d,%d", w.Times, w.Player.X, w.Player.Y)
	}
	if w := rs[1]; w.Times != 0 || w.Player.AP != rs[0].Player.AP {
		t.Errorf("zero-distance walk took %d steps", w.Times)
	}
	if a := rs[3]; a.Times != 3 || a.Player.AP != 97 {
		t.Errorf("three searches: times=%d ap=%v", a.Times, a.Player.AP)
	}
	if a := rs[4]; a.Times < 1 || !strings.Contains(a.Outcome, "find a") {
		t.Errorf("search until = %+v", a)
	}
	inv := rs[5].Player.Inventory
	if inv["stick"] != 3 || inv["bark"] != 0 || inv["chestnut"] != 0 || inv["staff"] != 0 {
		t.Errorf("forage inv = %v", inv)
	}
	if got := rs[9].Scene.Season; got != "Winter" {
		t.Errorf("season = %q, want Winter", got)
	}

	for _, tc := range []struct{ name, command, want string }{
		{"expect mismatch", `{"do":"act","as":"Alice","action":"search","expect":"gold"}`, "not as expected"},
		{"until unmet", `{"do":"act","as":"Alice","action":"search","times":2,"until":"gold"}`, "after 2 times"},
		{"look mismatch", `{"do":"look","as":"Alice","expect":"castle"}`, "nothing Alice sees"},
		{"times too high", `{"do":"act","as":"Alice","action":"search","times":2001}`, "times 2001"},
		{"negative forage times", `{"do":"forage","as":"Alice","until_has":{"stick":1},"times":-1}`, "times -1"},
		{"walk unreachable", `{"do":"walk","as":"Alice","x":17,"y":-19}`, "no way"},
		{"forage empty", `{"do":"forage","as":"Alice","until_has":{}}`, "names no item"},
		{"forage bad item", `{"do":"forage","as":"Alice","until_has":{"gold":1}}`, `item "gold"`},
		{"forage bad drop", `{"do":"forage","as":"Alice","until_has":{"stick":1},"drop":["gold"]}`, `item "gold"`},
		{"forage limit", `{"do":"forage","as":"Alice","until_has":{"flint":1},"times":5}`, "stuck"},
		{"hunt no prey", `{"do":"hunt","as":"Alice","creature":"deer"}`, "no deer to hunt"},
		{"hunt bad creature", `{"do":"hunt","as":"Alice","creature":"dragon"}`, `creature "dragon"`},
		{"hunt bad weapon", `{"do":"hunt","as":"Alice","creature":"deer","item":"laser"}`, `item "laser"`},
		{"settlement bad edit", `{"do":"settlement","as":"Alice","name":"Oakhold","set":"leader","value":"Alice"}`, `set "leader"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rs, out, err := playScript(t, world+tc.command, fixedPlayFlags...)
			if !errors.Is(err, ErrPlayFailed) || len(rs) != 7 {
				t.Fatalf("err = %v\n%s", err, out)
			}
			if bad := rs[6]; bad.OK || !strings.Contains(bad.Error, tc.want) {
				t.Errorf("error = %q, want substring %q", bad.Error, tc.want)
			}
		})
	}

	t.Run("stuck when out of AP", func(t *testing.T) {
		script := world + `
{"do":"act","as":"Alice","action":"search","times":100}
{"do":"forage","as":"Alice","until_has":{"thyme":50}}
`
		rs, out, err := playScript(t, script, fixedPlayFlags...)
		if !errors.Is(err, ErrPlayFailed) {
			t.Fatalf("err = %v\n%s", err, out)
		}
		if bad := rs[len(rs)-1]; !strings.Contains(bad.Error, "stuck") {
			t.Errorf("error = %q, want stuck", bad.Error)
		}
	})
}

func TestPlainText(t *testing.T) {
	for in, want := range map[string]string{
		"":                                                         "",
		"You head <b>North</b>.":                                   "You head North.",
		"one<br>two<br />  three":                                  "one two three",
		`<a href="/profile/alice">@Alice</a> &amp; Bram &lt;3`:     "@Alice & Bram <3",
		`<div class="action">Hi!<div class="time">1s ago</div></div>`: "Hi!",
	} {
		if got := plainText(in); got != want {
			t.Errorf("plainText(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestDevMap verifies the expanded 6,180-tile world map and confirms wildlife
// spawns across all five non-blocked regions.
func TestDevMap(t *testing.T) {
	db := filepath.Join(t.TempDir(), "devmap.db")
	days := filepath.Join(t.TempDir(), "days.jsonl")
	if err := os.WriteFile(days, []byte(`{"do":"tick","group":"day","times":2}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rs, out, err := playScript(t, "", "-db", db, "-seed", "1", "-now", "2013-01-06T12:00:00Z",
		"../../scripts/dev-map.jsonl", days)
	if err != nil {
		t.Fatalf("play dev-map: %v\n%s", err, out)
	}
	if len(rs) < 10 {
		t.Fatalf("%d results", len(rs))
	}

	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	err = st.View(t.Context(), func(tx *store.Tx) error {
		n, err := tx.CountTiles()
		if err != nil {
			return err
		}
		if n != 6180 {
			t.Errorf("CountTiles = %d, want 6180", n)
		}
		// Spot-check expanded frontier corners and just beyond them.
		for _, c := range []struct {
			x, y   int
			exists bool
		}{
			{-86, 27, true}, {-87, 27, false},
			{18, -15, true}, {19, -15, false},
			{10, 62, true}, {11, 62, false},
		} {
			_, err := tx.TileAt(c.x, c.y, 0)
			got := err == nil
			if got != c.exists {
				t.Errorf("tile (%d,%d) exists=%t, want %t", c.x, c.y, got, c.exists)
			}
		}

		creatures, err := tx.AllCreatures()
		if err != nil {
			return err
		}
		regions := map[string]bool{}
		for _, cr := range creatures {
			tile, err := tx.TileAt(cr.X, cr.Y, 0)
			if err != nil {
				return err
			}
			if tile.Region != "" {
				regions[tile.Region] = true
			}
		}
		want := []string{"ferals", "hermit_lake", "latis_plains", "northern_crags", "westwood"}
		if got := slices.Sorted(maps.Keys(regions)); !slices.Equal(got, want) {
			t.Errorf("wildlife regions = %v, want %v (%d creatures)", got, want, len(creatures))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestPlaythrough runs the cheat-free organic playthrough on the expanded 6,180-tile
// world across all four seasons and an additional seed.
func TestPlaythrough(t *testing.T) {
	scripts := []string{"../../scripts/dev-map.jsonl", "../../scripts/playthrough.jsonl"}
	for _, tc := range []struct{ name, seed, now string }{
		{"Spring", "1", "2013-01-06T12:00:00Z"},
		{"Summer", "2", "2013-01-09T12:00:00Z"},
		{"Autumn", "3", "2013-01-12T12:00:00Z"},
		{"Winter", "4", "2013-01-15T12:00:00Z"},
		{"Seed7", "7", "2013-01-06T12:00:00Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"-db", store.Memory, "-seed", tc.seed, "-now", tc.now, "-no-cheats"}, scripts...)
			rs, _, err := playScript(t, "", args...)
			if err != nil {
				last := rs[len(rs)-1]
				t.Fatalf("play: %v\nline %d (%s): %s", err, last.Line, last.Do, last.Error)
			}
			var alice, bram, dana *playPlayer
			hunts := 0
			for _, r := range rs {
				if r.Player != nil {
					switch r.Player.Name {
					case "Alice":
						alice = r.Player
					case "Bram":
						bram = r.Player
					case "Dana":
						dana = r.Player
					}
				}
				if r.Do == "hunt" && r.Times > 0 {
					hunts++
				}
			}
			if alice == nil || alice.HP < 10 || alice.X != -78 || alice.Y != 40 ||
				!slices.Contains(alice.Skills, "construction") ||
				!slices.Contains(alice.Skills, "hafting") ||
				!slices.Contains(alice.Skills, "forest_walk") ||
				!slices.Contains(alice.Skills, "settling") {
				t.Errorf("Alice = %+v", alice)
			}
			if bram == nil || bram.Inventory["pelt"] < 1 || bram.XP["warrior"] == 0 || bram.XP["herbalist"] == 0 || bram.Kills < 1 || bram.Revives < 1 {
				t.Errorf("Bram = %+v", bram)
			}
			if dana == nil {
				t.Errorf("Dana missing from results")
			}
			if hunts != 1 {
				t.Errorf("hunts = %d, want 1", hunts)
			}
		})
	}
}

// TestPlaythroughFeatures runs the dev-cheat feature-coverage script on the expanded map.
func TestPlaythroughFeatures(t *testing.T) {
	args := []string{"-db", store.Memory, "../../scripts/dev-map.jsonl", "../../scripts/playthrough-features.jsonl"}
	rs, _, err := playScript(t, "", args...)
	if err != nil {
		last := rs[len(rs)-1]
		t.Fatalf("play features: %v\nline %d (%s): %s", err, last.Line, last.Do, last.Error)
	}
	if len(rs) < 100 {
		t.Errorf("got %d results, want >= 100", len(rs))
	}
}

// Issue #2: a refusal partway through a repeated act must not roll back the
// iterations that succeeded before it.
func TestPlayRepeatedActKeepsProgress(t *testing.T) {
	// Each search costs 1 AP and Alice starts with 100.
	t.Run("times loop stops at the refusal and keeps earlier iterations", func(t *testing.T) {
		rs, out, err := playScript(t, playWorld+`
{"do":"act","as":"Alice","action":"search","times":120}
{"do":"assert_player","as":"Alice","ap_max":0.5}
`, fixedPlayFlags...)
		if err != nil {
			t.Fatalf("play: %v\n%s", err, out)
		}
		act := rs[len(rs)-2]
		if !act.OK || !strings.Contains(act.Outcome, "enough AP") {
			t.Errorf("act: ok=%v outcome=%q, want ok with the AP refusal", act.OK, act.Outcome)
		}
		if act.Times != 100 {
			t.Errorf("act: times=%d, want the 100 searches that succeeded", act.Times)
		}
		if act.Player == nil || act.Player.AP > 0.5 {
			t.Errorf("act: player=%+v, want AP spent", act.Player)
		}
	})

	t.Run("a refusal can satisfy expect_error", func(t *testing.T) {
		_, out, err := playScript(t, playWorld+`
{"do":"act","as":"Alice","action":"search","times":120,"expect_error":"enough AP"}
{"do":"assert_player","as":"Alice","ap_max":0.5}
`, fixedPlayFlags...)
		if err != nil {
			t.Fatalf("play: %v\n%s", err, out)
		}
	})

	t.Run("a refusal on the first iteration changes nothing", func(t *testing.T) {
		rs, out, err := playScript(t, playWorld+`
{"do":"act","as":"Alice","action":"search","times":100}
{"do":"act","as":"Alice","action":"search","times":5}
`, fixedPlayFlags...)
		if err != nil {
			t.Fatalf("play: %v\n%s", err, out)
		}
		act := rs[len(rs)-1]
		if !act.OK || !strings.Contains(act.Outcome, "enough AP") || act.Times != 0 {
			t.Errorf("act: ok=%v outcome=%q times=%d, want ok, the AP refusal, and 0 times", act.OK, act.Outcome, act.Times)
		}
	})

	t.Run("an until loop ended by a refusal fails but keeps its actions", func(t *testing.T) {
		rs, out, err := playScript(t, playWorld+`
{"do":"act","as":"Alice","action":"search","times":120,"until":"no such outcome"}
{"do":"assert_player","as":"Alice","ap_max":0.5}
`, append([]string{"-keep-going"}, fixedPlayFlags...)...)
		if err == nil {
			t.Fatalf("play succeeded, want the unmet until to fail\n%s", out)
		}
		act, check := rs[len(rs)-2], rs[len(rs)-1]
		if act.OK || !strings.Contains(act.Error, "without") {
			t.Errorf("act: ok=%v error=%q, want an unmet-until failure", act.OK, act.Error)
		}
		if !check.OK {
			t.Errorf("searches before the refusal were rolled back: %s", check.Error)
		}
	})

	t.Run("an exhausted until loop can still satisfy expect_error", func(t *testing.T) {
		_, out, err := playScript(t, playWorld+`
{"do":"act","as":"Alice","action":"search","times":3,"until":"no such outcome","expect_error":"not as expected"}
{"do":"assert_player","as":"Alice","ap_min":96.5,"ap_max":97.5}
`, fixedPlayFlags...)
		if err != nil {
			t.Fatalf("play: %v\n%s", err, out)
		}
	})
}
