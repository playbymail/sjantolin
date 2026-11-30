// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/playbymail/sjantolin/internal/cerrs"
	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// fuzzReader hands out values from the fuzzer's input; once the input runs
// out every read returns zero.
type fuzzReader struct {
	b []byte
}

func (r *fuzzReader) done() bool { return len(r.b) == 0 }

func (r *fuzzReader) byte() byte {
	if len(r.b) == 0 {
		return 0
	}
	c := r.b[0]
	r.b = r.b[1:]
	return c
}

func (r *fuzzReader) intn(n int) int {
	if n <= 0 {
		return 0
	}
	v := int(r.byte())<<8 | int(r.byte())
	return v % n
}

// smallInt returns a value biased toward small counts but able to reach
// zero, negatives, and extremes.
func (r *fuzzReader) smallInt() int {
	switch c := r.byte(); {
	case c < 160:
		return int(c % 12)
	case c < 200:
		return -int(c % 5)
	case c < 220:
		return int(c) * 37
	case c < 235:
		return math.MaxInt32
	case c < 245:
		return math.MinInt32
	default:
		return math.MaxInt64
	}
}

func (r *fuzzReader) str(max int) string {
	n := r.intn(max + 1)
	if n > len(r.b) {
		n = len(r.b)
	}
	s := string(r.b[:n])
	r.b = r.b[n:]
	return s
}

// pick returns one of opts, or occasionally a raw fuzz string.
func (r *fuzzReader) pick(opts []string) string {
	c := r.byte()
	if c >= 240 || len(opts) == 0 {
		return r.str(24)
	}
	if c >= 230 {
		return ""
	}
	return opts[r.intn(len(opts))]
}

type fuzzWorld struct {
	t       *testing.T
	d       *data.Data
	st      *store.Store
	rng     *Rand
	now     time.Time
	players []int
	names   []string
	log     []string
}

var fuzzData *data.Data

func fuzzLoadData(t *testing.T) *data.Data {
	if fuzzData == nil {
		fuzzData = loadTestData(t)
	}
	return fuzzData
}

func newFuzzWorld(t *testing.T, seed uint64) *fuzzWorld {
	d := fuzzLoadData(t)
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.InitSchema(t.Context()); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}
	w := &fuzzWorld{t: t, d: d, st: st, rng: NewRand(seed), now: time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)}

	terrains := []string{"grassland_1", "forest_2", "grassland_0", "lake_shallow", "cliff_face_low", "floodplain",
		"marsh", "hill_low_side", "river_shallow", "dirt", "forest_pine_3", "lake_shore", "sea_shallow", "wilderness"}
	err = st.Update(t.Context(), func(tx *store.Tx) error {
		for y := 0; y <= 8; y++ {
			for x := 0; x <= 8; x++ {
				tr := "grassland_1"
				if (x*7+y*3)%4 == 0 {
					tr = terrains[(x+y*9)%len(terrains)]
				}
				if err := tx.UpsertTile(x, y, 0, tr, "westwood"); err != nil {
					return err
				}
			}
		}
		for _, b := range []struct {
			x, y int
			id   string
		}{{4, 4, "hut"}, {5, 4, "campfire"}, {3, 4, "stockpile"}, {4, 5, "cottage"}, {2, 2, "field"}, {6, 6, "workshop"}} {
			bld := d.Buildings[b.id]
			if err := CreateBuilding(tx, &store.Tile{X: b.x, Y: b.y, Z: 0, Terrain: "grassland_1", Region: "westwood"}, bld, false); err != nil {
				return fmt.Errorf("building %s: %w", b.id, err)
			}
		}
		for i, name := range []string{"Alice", "Bob", "Carol", "Dave"} {
			id, err := tx.CreateCharacter(store.NewCharacter{
				Slug: strings.ToLower(name), Name: name, Email: strings.ToLower(name) + "@example.com",
				X: 3 + i%3, Y: 4, Z: 0, Now: w.now,
			})
			if err != nil {
				return err
			}
			w.players = append(w.players, id)
			w.names = append(w.names, name)
			for _, it := range []string{"axe_stone", "stone", "log", "flint", "bread", "pot_water", "poultice", "wheat", "sickle_stone", "stick", "ocarina"} {
				if d.Items[it] != nil {
					if err := tx.AddCharacterItem(id, it, 12); err != nil {
						return err
					}
				}
			}
			for _, tree := range []string{"crafter", "warrior", "herbalist", "wanderer"} {
				if err := tx.GiveXP(id, tree, 200); err != nil {
					return err
				}
			}
		}
		return tx.SetCharacterDeveloper(w.players[0], true)
	})
	if err != nil {
		t.Fatalf("world setup: %v", err)
	}
	return w
}

// step runs fn in its own transaction. Player-facing refusals are fine; any
// other error is a bug (the web layer turns those into 500s).
func (w *fuzzWorld) step(name string, fn func(tx *store.Tx) error) {
	w.log = append(w.log, name)
	err := w.st.Update(w.t.Context(), fn)
	if err == nil {
		return
	}
	if _, ok := AsUserError(err); ok {
		return
	}
	if errors.Is(err, errFuzzSkip) {
		return
	}
	var sentinel cerrs.Error
	if errors.As(err, &sentinel) {
		return // game sentinels such as ErrEmailTaken are handled by the web layer
	}
	w.t.Fatalf("non-user error from %s: %v\nsteps:\n  %s", name, err, strings.Join(w.log, "\n  "))
}

const errFuzzSkip = fuzzSkip("skip")

type fuzzSkip string

func (e fuzzSkip) Error() string { return string(e) }

func (w *fuzzWorld) fail(format string, args ...any) {
	w.t.Helper()
	w.t.Fatalf("%s\nsteps:\n  %s", fmt.Sprintf(format, args...), strings.Join(w.log, "\n  "))
}

func (w *fuzzWorld) checkInvariants() {
	err := w.st.View(w.t.Context(), func(tx *store.Tx) error {
		players, err := tx.AllPlayers()
		if err != nil {
			return err
		}
		creatures, err := tx.AllCreatures()
		if err != nil {
			return err
		}
		for _, c := range append(players, creatures...) {
			if c.HP < 0 || c.HP > c.HPMax {
				w.fail("%s (%d): hp %d outside [0, %d]", c.Name, c.ID, c.HP, c.HPMax)
			}
			if c.Z != 0 && c.Z != 1 {
				w.fail("%s (%d): z = %d", c.Name, c.ID, c.Z)
			}
			if c.Z == 1 {
				out, err := loadTileOrSynthetic(tx, c.X, c.Y, 0)
				if err != nil {
					return err
				}
				b := w.d.Buildings[out.Building]
				if b == nil || b.Interior == "" {
					w.fail("%s (%d): inside at %d,%d but exterior building is %q", c.Name, c.ID, c.X, c.Y, out.Building)
				}
			}
		}
		for _, c := range players {
			if c.APMilli < 0 {
				w.fail("%s: negative AP %d", c.Name, c.APMilli)
			}
			if c.APMilli > 100_000 {
				w.fail("%s: AP %d above 100", c.Name, c.APMilli)
			}
			if c.HPMax <= 0 {
				w.fail("%s: hp_max %d", c.Name, c.HPMax)
			}
			if c.Hunger < 0 {
				w.fail("%s: hunger %d", c.Name, c.Hunger)
			}
			if c.XPCrafter < 0 || c.XPWarrior < 0 || c.XPHerbalist < 0 || c.XPWanderer < 0 {
				w.fail("%s: negative xp c%d w%d h%d wa%d", c.Name, c.XPCrafter, c.XPWarrior, c.XPHerbalist, c.XPWanderer)
			}
			items, err := tx.CharacterItems(c.ID)
			if err != nil {
				return err
			}
			for _, it := range items {
				if it.Count <= 0 {
					w.fail("%s: item %s count %d", c.Name, it.ItemID, it.Count)
				}
				if w.d.Items[it.ItemID] == nil {
					w.fail("%s: unknown item %q", c.Name, it.ItemID)
				}
			}
			skills, err := tx.CharacterSkills(c.ID)
			if err != nil {
				return err
			}
			if len(skills)+1 != c.Level {
				w.fail("%s: level %d but %d skills %v", c.Name, c.Level, len(skills), skills)
			}
			if c.SettlementID != 0 {
				s, err := tx.SettlementByID(c.SettlementID)
				if err != nil {
					w.fail("%s: settlement %d: %v", c.Name, c.SettlementID, err)
				}
				if s.Destroyed != nil {
					w.fail("%s: member of destroyed settlement %s", c.Name, s.Name)
				}
			}
		}
		settlements, err := tx.AllSettlements()
		if err != nil {
			return err
		}
		slugs := map[string]bool{}
		for _, s := range settlements {
			if s.Slug == "" || slugs[s.Slug] {
				w.fail("settlement %q: empty or duplicate slug %q", s.Name, s.Slug)
			}
			slugs[s.Slug] = true
			if s.Destroyed != nil || s.LeaderID == 0 {
				continue
			}
			leader, err := tx.CharacterByID(s.LeaderID)
			if err != nil {
				w.fail("settlement %s: leader %d: %v", s.Name, s.LeaderID, err)
			}
			if leader.SettlementID != s.ID {
				w.fail("settlement %s: leader %s belongs to settlement %d", s.Name, leader.Name, leader.SettlementID)
			}
		}
		for z := 0; z <= 1; z++ {
			tiles, err := tx.AllTilesByZ(z)
			if err != nil {
				return err
			}
			for _, tl := range tiles {
				if w.d.Terrains[tl.Terrain] == nil {
					w.fail("tile %d,%d,%d: unknown terrain %q", tl.X, tl.Y, tl.Z, tl.Terrain)
				}
				if tl.Building != "" && w.d.Buildings[tl.Building] == nil {
					w.fail("tile %d,%d,%d: unknown building %q", tl.X, tl.Y, tl.Z, tl.Building)
				}
				if tl.Building != "" && z == 0 && tl.HP < 0 {
					w.fail("tile %d,%d,%d: building %s hp %d", tl.X, tl.Y, tl.Z, tl.Building, tl.HP)
				}
				items, err := tx.TileItems(tl.X, tl.Y, tl.Z)
				if err != nil {
					return err
				}
				for _, it := range items {
					if it.Count <= 0 {
						w.fail("tile %d,%d,%d: item %s count %d", tl.X, tl.Y, tl.Z, it.ItemID, it.Count)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		w.fail("invariants: %v", err)
	}
}

func (w *fuzzWorld) settlementIDs(tx *store.Tx) []int {
	all, err := tx.AllSettlements()
	if err != nil {
		return nil
	}
	ids := make([]int, 0, len(all)+1)
	for _, s := range all {
		ids = append(ids, s.ID)
	}
	return append(ids, 0, 9999)
}

func (w *fuzzWorld) charID(r *fuzzReader) int {
	switch c := r.byte(); {
	case c < 230:
		return w.players[int(c)%len(w.players)]
	case c < 240:
		return 0
	default:
		return int(c) * 13
	}
}

func optStr(r *fuzzReader, max int) *string {
	if r.byte()%2 == 0 {
		return nil
	}
	s := r.str(max)
	return &s
}

func runFuzzEngine(t *testing.T, input []byte) {
	r := &fuzzReader{b: input}
	w := newFuzzWorld(t, uint64(r.byte())<<8|uint64(r.byte()))
	d := w.d
	actionKeys := AllActionKeys()
	dirs := []string{"n", "ne", "e", "se", "s", "sw", "w", "nw", "enter", "exit"}
	creatures := d.CreatureIDs
	urls := []string{"https://example.com/a.png", "http://x", "javascript:alert(1)", "ftp://x", "", "https://", "//evil", "https://example.com/" + strings.Repeat("a", 300)}

	for steps := 0; !r.done() && steps < 64; steps++ {
		actor := w.players[r.intn(len(w.players))]
		switch op := r.intn(22); op {
		case 0, 1, 2, 3, 4:
			key := r.pick(actionKeys)
			params := ActionParams{
				Item:     r.pick(d.ItemIDs),
				TargetID: w.charID(r),
				Quantity: r.smallInt(),
				Count:    r.smallInt(),
				Recipe:   r.pick(d.ItemIDs),
				Building: r.pick(d.BuildingIDs),
				Message:  r.str(40),
			}
			w.step(fmt.Sprintf("action %d %q %+v", actor, key, params), func(tx *store.Tx) error {
				_, err := ExecuteAction(tx, d, w.now, w.rng, actor, key, params)
				return err
			})
		case 5, 6:
			dir := r.pick(dirs)
			w.step(fmt.Sprintf("move %d %q", actor, dir), func(tx *store.Tx) error {
				return Move(tx, d, w.now, actor, dir)
			})
		case 7:
			prefixes := []string{"", "/w @Bob ", "/s ", "/e ", "/me ", "/w Bob ", "/w @Nobody ", "/", "/ooc ", "/w @"}
			text := r.pick(prefixes) + r.str(60)
			w.step(fmt.Sprintf("chat %d %q", actor, text), func(tx *store.Tx) error {
				return ParseAndSendChat(tx, w.now, w.rng, actor, text)
			})
		case 8:
			skill := r.pick(d.SkillIDs)
			sell := r.byte()%3 == 0
			w.step(fmt.Sprintf("skill %d %q sell=%v", actor, skill, sell), func(tx *store.Tx) error {
				if sell {
					return SellSkill(tx, d, w.now, w.rng, actor, skill)
				}
				return BuySkill(tx, d, w.now, w.rng, actor, skill)
			})
		case 9:
			name := r.pick([]string{"Riverbend", "Oakvale", "", "  ", "A", strings.Repeat("x", 80), "<b>x</b>", "Riverbend "}) + r.str(6)
			w.step(fmt.Sprintf("found %d %q", actor, name), func(tx *store.Tx) error {
				_, err := FoundSettlement(tx, d, w.now, w.rng, actor, name)
				return err
			})
		case 10:
			sub := r.intn(4)
			target := w.charID(r)
			sel := r.intn(8)
			w.step(fmt.Sprintf("governance %d op%d target=%d sel=%d", actor, sub, target, sel), func(tx *store.Tx) error {
				ids := w.settlementIDs(tx)
				sid := ids[sel%len(ids)]
				switch sub {
				case 0:
					return VoteForMember(tx, w.now, w.rng, sid, actor, target)
				case 1:
					return EvictMember(tx, w.now, w.rng, sid, actor, target)
				case 2:
					return PromoteMember(tx, w.now, w.rng, sid, actor, target)
				default:
					return LeaveSettlement(tx, w.now, w.rng, sid, actor)
				}
			})
		case 11:
			sel := r.intn(8)
			w.step(fmt.Sprintf("join %d sel=%d", actor, sel), func(tx *store.Tx) error {
				ids := w.settlementIDs(tx)
				s, err := tx.SettlementByID(ids[sel%len(ids)])
				if err != nil {
					return errFuzzSkip
				}
				c, err := tx.CharacterByID(actor)
				if err != nil {
					return err
				}
				return JoinSettlement(tx, w.now, w.rng, c, s)
			})
		case 12:
			req := UpdateProfileRequest{Bio: optStr(r, 80), Title: optStr(r, 20), BcryptCost: bcrypt.MinCost}
			if r.byte()%2 == 0 {
				u := r.pick(urls)
				req.ImageURL = &u
			}
			if r.byte()%4 == 0 {
				e := r.pick([]string{"bob@example.com", "new@example.com", "bad", "", "ALICE@EXAMPLE.COM"})
				req.Email = &e
			}
			if r.byte()%8 == 0 {
				p := r.str(12)
				req.Password = &p
			}
			w.step(fmt.Sprintf("profile %d %+v", actor, req), func(tx *store.Tx) error {
				return UpdateProfile(tx, d, actor, req)
			})
		case 13:
			sel := r.intn(8)
			req := UpdateSettlementProfileRequest{
				Name: r.str(20), Description: r.str(60), ImageURL: r.pick(urls), Motto: r.str(20),
				LeaderTitle: r.str(10), MemberTitle: r.str(10), ProvisionalTitle: r.str(10),
				WebsiteURL: r.pick(urls), Open: r.byte()%2 == 0,
			}
			w.step(fmt.Sprintf("settlement profile sel=%d %+v", sel, req), func(tx *store.Tx) error {
				ids := w.settlementIDs(tx)
				return UpdateSettlementProfile(tx, ids[sel%len(ids)], req)
			})
		case 14:
			group := []string{"ap", "hourly", "day"}[r.intn(3)]
			w.step("tick "+group, func(tx *store.Tx) error {
				_, err := RunTickTx(tx, d, w.now, w.rng, group)
				return err
			})
		case 15:
			secs := r.intn(4 * 24 * 3600)
			w.now = w.now.Add(time.Duration(secs) * time.Second)
			w.log = append(w.log, fmt.Sprintf("advance %ds", secs))
		case 16, 17:
			sub := r.intn(12)
			item := r.pick(d.ItemIDs)
			qty := r.smallInt()
			bld := r.pick(d.BuildingIDs)
			x, y, z := r.intn(12)-2, r.intn(12)-2, r.intn(3)
			cr := r.pick(creatures)
			terr := r.pick(d.TerrainIDs)
			reg := r.pick(d.RegionIDs)
			target := w.names[r.intn(len(w.names))]
			w.step(fmt.Sprintf("dev %d op%d item=%q qty=%d bld=%q xyz=%d,%d,%d cr=%q terr=%q reg=%q target=%q", actor, sub, item, qty, bld, x, y, z, cr, terr, reg, target), func(tx *store.Tx) error {
				switch sub {
				case 0:
					// Huge stacks make the day tick loop per item (#8); keep
					// them bounded so fuzzing explores other paths.
					if qty > 1000 {
						qty %= 1000
					}
					return DevMaterializeItem(tx, d, actor, item, qty)
				case 1:
					return DevConstructBuilding(tx, d, actor, bld)
				case 2:
					return DevTeleportToCoords(tx, d, w.now, actor, x, y, z)
				case 3:
					_, err := DevSpawnCreature(tx, d, w.now, actor, cr)
					return err
				case 4:
					return DevPaintTile(tx, d, x, y, z, terr, reg)
				case 5:
					return DevDestroyBuilding(tx, d, w.now, w.rng, actor)
				case 6:
					return DevDaze(tx, w.now, actor)
				case 7:
					return DevReplenishHP(tx, w.now, actor)
				case 8:
					return DevReplenishAP(tx, actor)
				case 9:
					return DevTeleportToCharacter(tx, d, w.now, actor, target)
				case 10:
					_, err := ManagePaintTile(tx, d, x, y, terr, reg)
					return err
				default:
					return DevAnnounce(tx, w.now, w.rng, item)
				}
			})
		case 18:
			sub := r.intn(3)
			w.step(fmt.Sprintf("tick job %d", sub), func(tx *store.Tx) error {
				switch sub {
				case 0:
					_, err := TickMoveCreatures(tx, d, w.now, w.rng)
					return err
				case 1:
					_, err := TickSpawnCreatures(tx, d, w.now, w.rng)
					return err
				default:
					_, err := TickHoldElections(tx, w.now, w.rng)
					return err
				}
			})
		case 19, 20:
			sub := r.intn(10)
			page := r.smallInt()
			metric := r.pick([]string{"active", "alive", "frags", "kills", "deaths", "revives", "oldies", "survival", "younguns", "favor", "oldest", "newest", "bigtown", "inactive"})
			slug := r.pick([]string{"alice", "bob", "carol", "dave", "nobody"})
			w.step(fmt.Sprintf("view %d sub=%d page=%d metric=%q slug=%q", actor, sub, page, metric, slug), func(tx *store.Tx) error {
				var err error
				switch sub {
				case 0:
					_, err = LoadGameView(tx, d, w.now, actor)
				case 1:
					_, err = LoadMapView(tx, d, w.now, actor)
				case 2:
					_, err = LoadSkillsView(tx, actor)
				case 3:
					_, err = LoadChatPage(tx, actor, page, 25)
				case 4:
					_, err = LoadRankings(tx, d, w.now, metric, page%2 == 0)
				case 5:
					_, err = LoadProfileView(tx, d, slug, true)
				case 6:
					_, err = LoadSettleView(tx, actor)
				case 7:
					_, err = LoadDevView(tx, d, actor)
				case 8:
					all, aerr := tx.AllSettlements()
					if aerr != nil || len(all) == 0 {
						return errFuzzSkip
					}
					_, err = LoadSettlementView(tx, d, w.now, all[0].Slug, true)
				default:
					_, err = LoadChatPage(tx, actor, 0, page)
				}
				if errors.Is(err, store.ErrNotFound) && (sub == 5 || sub == 8) {
					return errFuzzSkip
				}
				return err
			})
		case 21:
			sub := r.intn(3)
			target := w.charID(r)
			w.step(fmt.Sprintf("admin %d target=%d", sub, target), func(tx *store.Tx) error {
				c, err := tx.CharacterByID(target)
				if err != nil {
					return errFuzzSkip
				}
				switch sub {
				case 0:
					_, err = AdminSetBanned(tx, c.Name, r.byte()%2 == 0)
				case 1:
					_, err = AdminSetDeveloper(tx, c.Slug, true)
				default:
					_, err = AdminGrantBadge(tx, d, w.now, c.Name, r.pick(d.BadgeIDs))
				}
				return err
			})
		}
		w.checkInvariants()
	}
}

func FuzzEngine(f *testing.F) {
	f.Add([]byte{0, 1, 0, 0, 0, 0, 1})
	f.Add([]byte("seed: search search move east build hut attack"))
	f.Add([]byte{3, 7, 0, 0, 2, 0, 0, 0, 5, 0, 5, 0, 1, 0, 3, 0, 0, 14, 0, 0, 0, 2, 0, 15, 255, 255, 0, 9, 0, 1})
	f.Fuzz(func(t *testing.T, input []byte) {
		runFuzzEngine(t, input)
	})
}
