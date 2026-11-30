// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bufio"
	"cmp"
	"container/heap"
	"context"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"maps"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/cerrs"
	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
	"github.com/playbymail/sjantolin/internal/web"
	"golang.org/x/crypto/bcrypt"
)

const (
	// ErrPlayFailed is returned by play when a command of the script failed.
	// The JSON result of that command says why.
	ErrPlayFailed = cerrs.Error("play: a command failed")
	// errPlay marks a command that is itself malformed: a missing or unknown
	// field, or a key/name that does not exist.
	errPlay = cerrs.Error("bad command")
	// errExpect marks a command that ran and did not satisfy an expectation or
	// assertion.
	errExpect = cerrs.Error("not as expected")
	// errStuck marks a multi-action command that could not make progress.
	errStuck = cerrs.Error("stuck")
	// errCheatsDisabled marks a dev cheat attempted under -no-cheats.
	errCheatsDisabled = cerrs.Error("dev cheats disabled (-no-cheats)")
)

const (
	// defaultTimes is the most times an act with "until" tries when "times" is
	// omitted; defaultForage is the default action budget for forage/hunt;
	// maxTimes is the hard cap on any repeated command.
	defaultTimes  = 100
	defaultForage = 500
	maxTimes      = 2000
	// maxPaint is the most tiles one paint command may set.
	maxPaint = 100 * 100
	// routeMargin is how far outside the bounding box between start and goal
	// Dijkstra pathfinding may detour (wide enough to route around Hermit Lake).
	routeMargin = 35
	// forageReach is how far forage looks for a fresh tile yielding a needed item.
	forageReach = 20
)

// playResult is what play prints for one command, as one deterministic line of JSON.
type playResult struct {
	// Line is the 1-based line number across all script files read.
	Line int    `json:"line"`
	Do   string `json:"do,omitempty"`
	// OK is false when the command failed; Error explains why, and any partial
	// writes are rolled back. A game rule refusal ("Insufficient AP") is OK
	// unless expect/expect_error rejects it. A refusal partway through a
	// repeated act ends the loop but keeps the iterations before it.
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	// Outcome is what the game told the player as plain text; HTML is the
	// rendered HTML as the web UI produces it.
	Outcome string `json:"outcome,omitempty"`
	HTML    string `json:"html,omitempty"`
	// Redirect is the path an action sends the browser to, if any.
	Redirect string `json:"redirect,omitempty"`
	// Now is the script clock timestamp when the command ran.
	Now    time.Time   `json:"now,omitzero"`
	Player *playPlayer `json:"player,omitempty"`
	Scene  *playScene  `json:"scene,omitempty"`
	// Changed lists summaries produced by admin, dev, or tick commands.
	Changed []string `json:"changed,omitempty"`
	// Tiles is how many tiles a paint or bootstrap command wrote.
	Tiles int `json:"tiles,omitzero"`
	// Times is how many actions a repeated or multi-step command took.
	Times int `json:"times,omitzero"`
}

// playPlayer is the snapshot of a player's state after a command.
type playPlayer struct {
	ID         int            `json:"id"`
	Name       string         `json:"name"`
	Slug       string         `json:"slug"`
	X          int            `json:"x"`
	Y          int            `json:"y"`
	Z          int            `json:"z"`
	HP         int            `json:"hp"`
	MaxHP      int            `json:"max_hp"`
	AP         float64        `json:"ap"`
	Hunger     int            `json:"hunger"`
	Level      int            `json:"level"`
	XP         map[string]int `json:"xp"`
	Weight     int            `json:"weight"`
	Kills      int            `json:"kills,omitzero"`
	Frags      int            `json:"frags,omitzero"`
	Deaths     int            `json:"deaths,omitzero"`
	Revives    int            `json:"revives,omitzero"`
	Settlement string         `json:"settlement,omitempty"`
	Inventory  map[string]int `json:"inventory"`
	Skills     []string       `json:"skills"`
	Badges     []string       `json:"badges,omitempty"`
}

// playScene is what a player can see at their current coordinates.
type playScene struct {
	Season      string         `json:"season"`
	Date        string         `json:"date"`
	Region      string         `json:"region"`
	Terrain     string         `json:"terrain,omitempty"`
	TileHP      int            `json:"tile_hp"`
	Searches    int            `json:"searches,omitzero"`
	Building    string         `json:"building,omitempty"`
	BuildingHP  int            `json:"building_hp,omitzero"`
	Writing     string         `json:"writing,omitempty"`
	Settlement  string         `json:"settlement,omitempty"`
	Description string         `json:"description"`
	Actions     []string       `json:"actions"`
	Players     []string       `json:"players"`
	Creatures   []playCreature `json:"creatures"`
	Items       map[string]int `json:"items,omitempty"`
	Messages    []string       `json:"messages"`
}

// playCreature is a wildlife creature standing on the player's tile.
type playCreature struct {
	ID   int    `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	HP   int    `json:"hp"`
}

// playTarget identifies the target of an action. It accepts either a structured
// object ({"user":"Bram"}, {"creature":12}, {"animal":12}, {"alias":"sq1"},
// {"kind":"squirrel"}) or a plain string ("Bram", "sq1", "squirrel").
type playTarget struct {
	Raw      string `json:"-"`
	User     string `json:"user,omitempty"`
	Creature int    `json:"creature,omitzero"`
	Animal   int    `json:"animal,omitzero"`
	Alias    string `json:"alias,omitempty"`
	Kind     string `json:"kind,omitempty"`
}

func (pt *playTarget) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		*pt = playTarget{Raw: s}
		return nil
	}
	type targetObj struct {
		User     string `json:"user,omitempty"`
		Creature int    `json:"creature,omitzero"`
		Animal   int    `json:"animal,omitzero"`
		Alias    string `json:"alias,omitempty"`
		Kind     string `json:"kind,omitempty"`
	}
	var obj targetObj
	if err := json.Unmarshal(raw, &obj, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	*pt = playTarget{
		User:     obj.User,
		Creature: obj.Creature,
		Animal:   obj.Animal,
		Alias:    obj.Alias,
		Kind:     obj.Kind,
	}
	return nil
}

// playTile is an inline tile specification for bootstrap commands.
type playTile struct {
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Terrain string `json:"terrain"`
	Region  string `json:"region,omitempty"`
}

// Per-command JSON structs. Unknown members are rejected on every command.
type (
	playBootstrap struct {
		Do          string     `json:"do"`
		Comment     string     `json:"comment,omitempty"`
		ExpectError string     `json:"expect_error,omitempty"`
		Map         string     `json:"map,omitempty"`
		Tiles       []playTile `json:"tiles,omitempty"`
		Admin       string     `json:"admin,omitempty"`
		Email       string     `json:"email,omitempty"`
		Password    string     `json:"password,omitempty"`
		X           *int       `json:"x,omitempty"`
		Y           *int       `json:"y,omitempty"`
	}
	playSignup struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		Name        string `json:"name"`
		Email       string `json:"email,omitempty"`
		Password    string `json:"password,omitempty"`
		Settlement  string `json:"settlement,omitempty"`
	}
	playLogin struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		Email       string `json:"email"`
		Password    string `json:"password"`
	}
	playAct struct {
		Do          string      `json:"do"`
		Comment     string      `json:"comment,omitempty"`
		ExpectError string      `json:"expect_error,omitempty"`
		As          string      `json:"as"`
		Action      string      `json:"action"`
		Item        string      `json:"item,omitempty"`
		Recipe      string      `json:"recipe,omitempty"`
		Building    string      `json:"building,omitempty"`
		Number      int         `json:"number,omitzero"`
		Count       int         `json:"count,omitzero"`
		Quantity    int         `json:"quantity,omitzero"`
		Dir         string      `json:"dir,omitempty"`
		X           int         `json:"x,omitzero"`
		Y           int         `json:"y,omitzero"`
		Z           int         `json:"z,omitzero"`
		Text        string      `json:"text,omitempty"`
		Message     string      `json:"message,omitempty"`
		Option      string      `json:"option,omitempty"`
		Target      *playTarget `json:"target,omitempty"`
		Times       int         `json:"times,omitzero"`
		Until       string      `json:"until,omitempty"`
		Expect      string      `json:"expect,omitempty"`
	}
	playLook struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		As          string `json:"as"`
		Expect      string `json:"expect,omitempty"`
	}
	playWalk struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		As          string `json:"as"`
		X           int    `json:"x"`
		Y           int    `json:"y"`
	}
	playForage struct {
		Do          string         `json:"do"`
		Comment     string         `json:"comment,omitempty"`
		ExpectError string         `json:"expect_error,omitempty"`
		As          string         `json:"as"`
		UntilHas    map[string]int `json:"until_has"`
		Drop        []string       `json:"drop,omitempty"`
		Times       int            `json:"times,omitzero"`
	}
	playHunt struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		As          string `json:"as"`
		Creature    string `json:"creature,omitempty"`
		Animal      string `json:"animal,omitempty"`
		Item        string `json:"item,omitempty"`
		Times       int    `json:"times,omitzero"`
	}
	playChat struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		As          string `json:"as"`
		Text        string `json:"text"`
		Expect      string `json:"expect,omitempty"`
	}
	playSettle struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		As          string `json:"as"`
		Name        string `json:"name"`
		Expect      string `json:"expect,omitempty"`
	}
	playSkill struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		As          string `json:"as"`
		Buy         string `json:"buy,omitempty"`
		Sell        string `json:"sell,omitempty"`
		Expect      string `json:"expect,omitempty"`
	}
	playVote struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		As          string `json:"as"`
		Candidate   string `json:"candidate"`
		Settlement  string `json:"settlement,omitempty"`
		Expect      string `json:"expect,omitempty"`
	}
	playSettlement struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		As          string `json:"as"`
		Name        string `json:"name"`
		// Single-field style (shintolin-aligned): set + value.
		Set   string `json:"set,omitempty"`
		Value string `json:"value,omitempty"`
		// Multi-field style (sjantolin-enhanced).
		NewName          *string `json:"new_name,omitempty"`
		Description      *string `json:"description,omitempty"`
		ImageURL         *string `json:"image_url,omitempty"`
		Motto            *string `json:"motto,omitempty"`
		LeaderTitle      *string `json:"leader_title,omitempty"`
		MemberTitle      *string `json:"member_title,omitempty"`
		ProvisionalTitle *string `json:"provisional_title,omitempty"`
		WebsiteURL       *string `json:"website_url,omitempty"`
		Open             *bool   `json:"open,omitempty"`
	}
	playPromote struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		As          string `json:"as"`
		Target      string `json:"target"`
		Settlement  string `json:"settlement,omitempty"`
		Expect      string `json:"expect,omitempty"`
	}
	playEvict struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		As          string `json:"as"`
		Target      string `json:"target"`
		Settlement  string `json:"settlement,omitempty"`
		Expect      string `json:"expect,omitempty"`
	}
	playLeaveSettlement struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		As          string `json:"as"`
		Settlement  string `json:"settlement,omitempty"`
		Expect      string `json:"expect,omitempty"`
	}
	playProfile struct {
		Do          string  `json:"do"`
		Comment     string  `json:"comment,omitempty"`
		ExpectError string  `json:"expect_error,omitempty"`
		As          string  `json:"as"`
		Bio         *string `json:"bio,omitempty"`
		ImageURL    *string `json:"image_url,omitempty"`
		Title       *string `json:"title,omitempty"`
	}
	playTick struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		Group       string `json:"group"`
		Times       int    `json:"times,omitzero"`
	}
	playAdmin struct {
		Do          string   `json:"do"`
		Comment     string   `json:"comment,omitempty"`
		ExpectError string   `json:"expect_error,omitempty"`
		Task        string   `json:"task"`
		Players     []string `json:"players,omitempty"`
		Player      string   `json:"player,omitempty"`
		Badge       string   `json:"badge,omitempty"`
		Password    string   `json:"password,omitempty"`
	}
	playDev struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		Task        string `json:"task"`
		As          string `json:"as,omitempty"`
		X           *int   `json:"x,omitempty"`
		Y           *int   `json:"y,omitempty"`
		Z           *int   `json:"z,omitempty"`
		Item        string `json:"item,omitempty"`
		Count       int    `json:"count,omitzero"`
		Category    string `json:"category,omitempty"`
		Amount      int    `json:"amount,omitzero"`
		Creature    string `json:"creature,omitempty"`
		Alias       string `json:"alias,omitempty"`
		Building    string `json:"building,omitempty"`
		Text        string `json:"text,omitempty"`
	}
	playPaint struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		Terrain     string `json:"terrain"`
		Region      string `json:"region,omitempty"`
		X           int    `json:"x"`
		Y           int    `json:"y"`
		Z           int    `json:"z,omitzero"`
		W           int    `json:"w,omitzero"`
		H           int    `json:"h,omitzero"`
	}
	playWait struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		For         string `json:"for,omitempty"`
		Until       string `json:"until,omitempty"`
	}
	playClock struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		Now         string `json:"now"`
	}
	playSeed struct {
		Do          string  `json:"do"`
		Comment     string  `json:"comment,omitempty"`
		ExpectError string  `json:"expect_error,omitempty"`
		Seed        *uint64 `json:"seed"`
	}
	playAssertPlayer struct {
		Do          string         `json:"do"`
		Comment     string         `json:"comment,omitempty"`
		ExpectError string         `json:"expect_error,omitempty"`
		As          string         `json:"as"`
		X           *int           `json:"x,omitempty"`
		Y           *int           `json:"y,omitempty"`
		Z           *int           `json:"z,omitempty"`
		HP          *int           `json:"hp,omitempty"`
		HPMin       *int           `json:"hp_min,omitempty"`
		HPMax       *int           `json:"hp_max,omitempty"`
		APMin       *float64       `json:"ap_min,omitempty"`
		APMax       *float64       `json:"ap_max,omitempty"`
		Level       *int           `json:"level,omitempty"`
		XPMin       map[string]int `json:"xp_min,omitempty"`
		KillsMin    *int           `json:"kills_min,omitempty"`
		FragsMin    *int           `json:"frags_min,omitempty"`
		DeathsMin   *int           `json:"deaths_min,omitempty"`
		RevivesMin  *int           `json:"revives_min,omitempty"`
		HasSkill    string         `json:"has_skill,omitempty"`
		LacksSkill  string         `json:"lacks_skill,omitempty"`
		HasItem     string         `json:"has_item,omitempty"`
		ItemCount   *int           `json:"item_count,omitempty"`
		ItemMin     *int           `json:"item_min,omitempty"`
		HasBadge    string         `json:"has_badge,omitempty"`
		Banned      *bool          `json:"banned,omitempty"`
		Developer   *bool          `json:"developer,omitempty"`
		Settlement  string         `json:"settlement,omitempty"`
	}
	playAssertTile struct {
		Do          string  `json:"do"`
		Comment     string  `json:"comment,omitempty"`
		ExpectError string  `json:"expect_error,omitempty"`
		X           *int    `json:"x"`
		Y           *int    `json:"y"`
		Z           *int    `json:"z,omitempty"`
		Terrain     string  `json:"terrain,omitempty"`
		Region      string  `json:"region,omitempty"`
		Building    string  `json:"building,omitempty"`
		HPMin       *int    `json:"hp_min,omitempty"`
		HPMax       *int    `json:"hp_max,omitempty"`
		Writing     *string `json:"writing,omitempty"`
		Settlement  string  `json:"settlement,omitempty"`
		HasItem     string  `json:"has_item,omitempty"`
		ItemCount   *int    `json:"item_count,omitempty"`
		ItemMin     *int    `json:"item_min,omitempty"`
	}
	playAssertSettlement struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		Settlement  string `json:"settlement"`
		Leader      string `json:"leader,omitempty"`
		Open        *bool  `json:"open,omitempty"`
		Destroyed   *bool  `json:"destroyed,omitempty"`
		MembersMin  *int   `json:"members_min,omitempty"`
		FavorMin    *int   `json:"favor_min,omitempty"`
	}
	playAssertMessage struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		As          string `json:"as"`
		Type        string `json:"type,omitempty"`
		Contains    string `json:"contains,omitempty"`
	}
	playAssertView struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		As          string `json:"as"`
		HasAction   string `json:"has_action,omitempty"`
		LacksAction string `json:"lacks_action,omitempty"`
	}
	playAssertRanking struct {
		Do          string `json:"do"`
		Comment     string `json:"comment,omitempty"`
		ExpectError string `json:"expect_error,omitempty"`
		Metric      string `json:"metric"`
		Top         string `json:"top,omitempty"`
		MinRows     *int   `json:"min_rows,omitempty"`
		DevView     bool   `json:"dev_view,omitempty"`
	}
)

// player runs script commands sequentially against one SQLite database.
type player struct {
	st        *store.Store
	data      *data.Data
	rand      *game.Rand
	start     time.Time
	ahead     time.Duration
	noCheats  bool
	creatures map[string]int // alias -> creature character ID
	// refused records a game-rule *game.UserError from the current command so
	// run() can satisfy expect_error checks cleanly.
	refused string
}

func (p *player) now() time.Time {
	start := p.start
	if start.IsZero() {
		start = time.Now()
	}
	return start.Add(p.ahead).UTC().Truncate(time.Second)
}

var playCommands = map[string]func(p *player, ctx context.Context, raw []byte, res *playResult) error{
	"bootstrap":         (*player).bootstrap,
	"signup":            (*player).signup,
	"login":             (*player).login,
	"act":               (*player).act,
	"look":              (*player).look,
	"walk":              (*player).walk,
	"forage":            (*player).forage,
	"hunt":              (*player).hunt,
	"chat":              (*player).chat,
	"settle":            (*player).settle,
	"skill":             (*player).skill,
	"vote":              (*player).vote,
	"settlement":        (*player).settlement,
	"promote":           (*player).promote,
	"evict":             (*player).evict,
	"leave_settlement":  (*player).leaveSettlement,
	"profile":           (*player).profile,
	"tick":              (*player).tick,
	"admin":             (*player).admin,
	"dev":               (*player).dev,
	"paint":             (*player).paint,
	"wait":              (*player).wait,
	"clock":             (*player).clock,
	"seed":              (*player).seed,
	"assert_player":     (*player).assertPlayer,
	"assert_tile":       (*player).assertTile,
	"assert_settlement": (*player).assertSettlement,
	"assert_message":    (*player).assertMessage,
	"assert_view":       (*player).assertView,
	"assert_ranking":    (*player).assertRanking,
}

// play drives the game without a web server, calling the same internal/game
// rules the HTTP handlers call and printing one deterministic JSON object per
// command. It stops at the first failing command unless -keep-going is set.
func play(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) (err error) {
	var (
		db        string
		seed      uint64
		start     string
		keepGoing bool
		noCheats  bool
	)
	fs := flag.NewFlagSet("sjantolin play", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: sjantolin -env <environment> play [flags] [script ...]")
		fmt.Fprintln(stderr, "\nReads commands, one JSON object to a line, from script files (or stdin when")
		fmt.Fprintln(stderr, "none are named, or \"-\"), and prints one JSON object for each. Blank lines")
		fmt.Fprintln(stderr, "and lines starting with # or // are skipped.")
		fmt.Fprintln(stderr, "\ncommands:")
		fmt.Fprintln(stderr, `  {"do":"bootstrap","map":"shintolin.tsv"}`)
		fmt.Fprintln(stderr, `  {"do":"signup","name":"Alice","password":"secret12"}`)
		fmt.Fprintln(stderr, `  {"do":"login","email":"alice@example.com","password":"secret12"}`)
		fmt.Fprintln(stderr, `  {"do":"act","as":"Alice","action":"move","dir":"e"}    or x, y, z offsets`)
		fmt.Fprintln(stderr, `  {"do":"act","as":"Alice","action":"search","times":40,"until":"find a"}`)
		fmt.Fprintln(stderr, `  {"do":"look","as":"Alice"}`)
		fmt.Fprintln(stderr, `  {"do":"walk","as":"Alice","x":-52,"y":-5}`)
		fmt.Fprintln(stderr, `  {"do":"forage","as":"Alice","until_has":{"stick":20,"staff":5},"drop":["bark","chestnut"]}`)
		fmt.Fprintln(stderr, `  {"do":"hunt","as":"Bram","creature":"deer","item":"axe_hand"}`)
		fmt.Fprintln(stderr, `  {"do":"chat","as":"Alice","text":"/say Hello!"}`)
		fmt.Fprintln(stderr, `  {"do":"settle","as":"Alice","name":"Oakhold"}`)
		fmt.Fprintln(stderr, `  {"do":"skill","as":"Alice","buy":"construction"}       or sell`)
		fmt.Fprintln(stderr, `  {"do":"vote","as":"Bram","candidate":"Alice"}`)
		fmt.Fprintln(stderr, `  {"do":"settlement","as":"Alice","name":"Oakhold","set":"motto","value":"Stand together"}`)
		fmt.Fprintln(stderr, `  {"do":"promote","as":"Alice","target":"Bram"}          also evict, leave_settlement`)
		fmt.Fprintln(stderr, `  {"do":"profile","as":"Alice","bio":"Founder.","title":"developer"}`)
		fmt.Fprintln(stderr, `  {"do":"tick","group":"ap"}                             or hourly, day; optional times`)
		fmt.Fprintln(stderr, `  {"do":"admin","task":"grant-ap","players":["Alice"]}`)
		fmt.Fprintln(stderr, `  {"do":"dev","task":"give_item","as":"Alice","item":"hoe","count":1}  (disabled by -no-cheats)`)
		fmt.Fprintln(stderr, `  {"do":"paint","terrain":"forest_3","region":"westwood","x":-80,"y":30,"w":6,"h":6}`)
		fmt.Fprintln(stderr, `  {"do":"wait","for":"24h"}                              or "until":"Spring"`)
		fmt.Fprintln(stderr, `  {"do":"clock","now":"2013-01-06T12:00:00Z"}            also {"do":"seed","seed":42}`)
		fmt.Fprintln(stderr, `  {"do":"assert_player","as":"Alice","hp":50,"has_skill":"construction"}`)
		fmt.Fprintln(stderr, `  {"do":"assert_tile","x":-70,"y":35,"building":"hut"}   also assert_settlement, assert_message, assert_view, assert_ranking`)
		fmt.Fprintln(stderr, "\nactions: move, say, settle, "+strings.Join(game.AllActionKeys(), ", "))
		fmt.Fprintln(stderr, `targets: "Bram", {"user":"Bram"}, {"creature":12}, {"alias":"sq1"}, {"kind":"deer"}`)
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	dbFlag(fs, &db)
	fs.Uint64Var(&seed, "seed", 0, "seed of the random source; 0 for unpredictable")
	fs.StringVar(&start, "now", "", "initial script clock timestamp in RFC3339 format (default real time)")
	fs.BoolVar(&keepGoing, "keep-going", false, "continue running the script after a command fails")
	fs.BoolVar(&noCheats, "no-cheats", false, "reject dev cheat commands")
	if err := fs.Parse(args); err != nil {
		return err
	}

	p := &player{
		rand:      game.NewRandomRand(),
		noCheats:  noCheats,
		creatures: map[string]int{},
	}
	if seed != 0 {
		p.rand = game.NewRand(seed)
	}
	if start != "" {
		if p.start, err = time.Parse(time.RFC3339, start); err != nil {
			return fmt.Errorf("play: -now: %w", err)
		}
	}
	if p.data, err = data.Load(); err != nil {
		return err
	}
	if p.st, err = store.Open(db); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, p.st.Close()) }()
	if err := p.st.InitSchema(ctx); err != nil {
		return err
	}

	inputs := []io.Reader{stdin}
	if fs.NArg() > 0 {
		inputs = nil
		for _, name := range fs.Args() {
			if name == "-" {
				inputs = append(inputs, stdin)
				continue
			}
			f, err := os.Open(name)
			if err != nil {
				return fmt.Errorf("play: %w", err)
			}
			defer f.Close()
			inputs = append(inputs, f)
		}
	}

	failed, line := false, 0
	for _, in := range inputs {
		lines := bufio.NewScanner(in)
		lines.Buffer(nil, 4<<20)
		for lines.Scan() {
			line++
			raw := strings.TrimSpace(lines.Text())
			if raw == "" || strings.HasPrefix(raw, "#") || strings.HasPrefix(raw, "//") {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			res := p.run(ctx, line, []byte(raw))
			out, err := json.Marshal(res, json.Deterministic(true))
			if err != nil {
				return err
			}
			if _, err := stdout.Write(append(out, '\n')); err != nil {
				return err
			}
			if !res.OK {
				failed = true
				if !keepGoing {
					return ErrPlayFailed
				}
			}
		}
		if err := lines.Err(); err != nil {
			return fmt.Errorf("play: %w", err)
		}
	}
	if failed {
		return ErrPlayFailed
	}
	return nil
}

func (p *player) run(ctx context.Context, line int, raw []byte) *playResult {
	res := &playResult{Line: line, Now: p.now()}
	p.refused = ""

	var head struct {
		Do          string `json:"do"`
		ExpectError string `json:"expect_error"`
	}
	err := json.Unmarshal(raw, &head)
	if err == nil {
		res.Do = head.Do
		do, ok := playCommands[head.Do]
		if !ok {
			err = fmt.Errorf("%w: do %q: want one of %s", errPlay, head.Do,
				strings.Join(slices.Sorted(maps.Keys(playCommands)), ", "))
		} else {
			err = do(p, ctx, raw, res)
		}
	}

	if head.ExpectError != "" {
		var got string
		switch {
		case err != nil:
			got = err.Error()
		case p.refused != "":
			got = p.refused
		default:
			return &playResult{
				Line:  line,
				Do:    res.Do,
				Now:   res.Now,
				Error: fmt.Sprintf("%s: expected error containing %q, got none", errExpect, head.ExpectError),
			}
		}
		if !strings.Contains(strings.ToLower(got), strings.ToLower(head.ExpectError)) {
			return &playResult{
				Line:  line,
				Do:    res.Do,
				Now:   res.Now,
				Error: fmt.Sprintf("%s: error %q does not contain %q", errExpect, got, head.ExpectError),
			}
		}
		res.OK = true
		if res.Outcome == "" {
			res.Outcome = got
		}
		return res
	}

	if err != nil {
		return &playResult{Line: line, Do: res.Do, Now: res.Now, Error: err.Error()}
	}
	res.OK = true
	return res
}

// decode decodes one command, rejecting any unknown JSON member.
func decode[T any](raw []byte) (*T, error) {
	cmd := new(T)
	if err := json.Unmarshal(raw, cmd, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("%w: %w", errPlay, err)
	}
	return cmd, nil
}

// latestMsgID returns the highest chat_messages.id currently visible to charID.
func latestMsgID(tx *store.Tx, charID int) (int, error) {
	msgs, err := tx.MessagesForRecipient(charID, 0, 1)
	if err != nil || len(msgs) == 0 {
		return 0, err
	}
	return msgs[0].ID, nil
}

// newMessagesHTML renders all messages for charID with id > afterID (oldest first)
// and returns both combined HTML and combined plain text.
func (p *player) newMessagesHTML(tx *store.Tx, charID, afterID int, now time.Time) (htm, text string, err error) {
	msgs, err := tx.MessagesForRecipient(charID, 0, 20)
	if err != nil {
		return "", "", err
	}
	var fresh []store.ChatMessage
	for _, m := range msgs {
		if m.ID > afterID {
			fresh = append(fresh, m)
		}
	}
	if len(fresh) == 0 {
		return "", "", nil
	}
	slices.Reverse(fresh)
	skills, err := tx.CharacterSkills(charID)
	if err != nil {
		return "", "", err
	}
	hasTriage := slices.Contains(skills, "triage")

	var htmlParts, textParts []string
	for _, m := range fresh {
		payload, err := game.DecodeMessagePayload(m.PayloadJSON)
		if err != nil {
			return "", "", err
		}
		rendered, err := web.RenderMessageHTML(p.data, game.GameMessage{Raw: m, Payload: payload}, charID, hasTriage, now)
		if err != nil {
			return "", "", err
		}
		htmlParts = append(htmlParts, rendered)
		if pt := plainText(rendered); pt != "" {
			textParts = append(textParts, pt)
		}
	}
	return strings.Join(htmlParts, "\n"), strings.Join(textParts, " "), nil
}

// asPlayer runs fn inside one write transaction as the named player. If fn
// returns a *game.UserError, the transaction rolls back cleanly, p.refused and
// res.Outcome record the refusal text, and res.Player is loaded in a read view
// (matching shintolin's refusal-as-outcome semantics).
func (p *player) asPlayer(ctx context.Context, name string, res *playResult, fn func(tx *store.Tx, c *store.Character) error) error {
	if name == "" {
		return fmt.Errorf(`%w: "as" names no player`, errPlay)
	}
	var charID int
	err := p.st.Update(ctx, func(tx *store.Tx) error {
		c, err := game.LookupPlayer(tx, name)
		if err != nil {
			return fmt.Errorf("player %q: %w", name, err)
		}
		charID = c.ID
		if err := fn(tx, c); err != nil {
			return err
		}
		res.Player, err = p.playerState(tx, c.ID)
		return err
	})
	if err != nil {
		if msg, ok := game.AsUserError(err); ok {
			p.refused = msg
			res.Outcome = msg
			if charID != 0 {
				_ = p.st.View(ctx, func(tx *store.Tx) error {
					ps, verr := p.playerState(tx, charID)
					if verr == nil {
						res.Player = ps
					}
					return nil
				})
			}
			return nil
		}
		return err
	}
	return nil
}

func (res *playResult) expect(want string) error {
	if want == "" {
		return nil
	}
	if !strings.Contains(res.Outcome, want) {
		return fmt.Errorf("%w: the outcome is %q, without %q", errExpect, res.Outcome, want)
	}
	return nil
}

func checkTimes(times int) error {
	if times < 0 || times > maxTimes {
		return fmt.Errorf("%w: times %d: want 1 to %d", errPlay, times, maxTimes)
	}
	return nil
}

// --- Commands ---

// The admin account a play bootstrap command creates when the script names none.
const (
	playDefaultAdmin    = "Ecce"
	playDefaultEmail    = "ecce@example.com"
	playDefaultPassword = "password"
)

func (p *player) bootstrap(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playBootstrap](raw)
	if err != nil {
		return err
	}
	// play builds throwaway worlds for scripted tests, so unlike the
	// bootstrap subcommand it supplies a well-known admin account by default
	// and hashes its password at the cheapest bcrypt cost.
	opts := game.BootstrapOptions{
		MapName:       cmd.Map,
		AdminName:     cmp.Or(cmd.Admin, playDefaultAdmin),
		AdminEmail:    cmp.Or(cmd.Email, playDefaultEmail),
		AdminPassword: cmp.Or(cmd.Password, playDefaultPassword),
		Now:           res.Now,
		BcryptCost:    bcrypt.MinCost,
	}
	if cmd.X != nil {
		opts.AdminX = *cmd.X
	}
	if cmd.Y != nil {
		opts.AdminY = *cmd.Y
	}
	if len(cmd.Tiles) > 0 {
		opts.Tiles = make([]data.MapTile, len(cmd.Tiles))
		for i, t := range cmd.Tiles {
			opts.Tiles[i] = data.MapTile{
				X:       t.X,
				Y:       t.Y,
				Terrain: t.Terrain,
				Region:  t.Region,
			}
		}
	}
	br, err := game.Bootstrap(ctx, p.st, p.data, opts)
	if err != nil {
		return err
	}
	res.Tiles = br.TilesLoaded
	return p.st.View(ctx, func(tx *store.Tx) error {
		ps, err := p.playerState(tx, br.AdminID)
		if err != nil {
			return err
		}
		res.Player = ps
		return nil
	})
}

func (p *player) signup(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playSignup](raw)
	if err != nil {
		return err
	}
	if cmd.Name == "" {
		return fmt.Errorf("%w: signup: name is required", errPlay)
	}
	email := cmd.Email
	if email == "" {
		email = game.Slugify(cmd.Name) + "@example.com"
	}
	pw := cmd.Password
	noLogin := false
	if pw == "" {
		pw = "placeholder"
		noLogin = true
	}
	return p.st.Update(ctx, func(tx *store.Tx) error {
		var settlementID int
		if cmd.Settlement != "" {
			s, err := lookupSettlement(tx, cmd.Settlement)
			if err != nil {
				return err
			}
			if s.Destroyed != nil {
				return fmt.Errorf("%w: settlement %q is destroyed", errStuck, s.Name)
			}
			if !s.Open {
				return fmt.Errorf("%w: settlement %q is not open to new players", errStuck, s.Name)
			}
			settlementID = s.ID
		}
		c, err := game.Register(tx, p.data, p.rand, res.Now, game.RegisterRequest{
			Username:     cmd.Name,
			Email:        email,
			Password:     pw,
			Password2:    pw,
			SettlementID: settlementID,
			BcryptCost:   bcrypt.MinCost,
		})
		if err != nil {
			return fmt.Errorf("signup %q: %w", cmd.Name, err)
		}
		if noLogin {
			// Without a password the player cannot log in through the web.
			if err := tx.SetCharacterPassword(c.ID, "!"); err != nil {
				return err
			}
		}
		res.Player, err = p.playerState(tx, c.ID)
		return err
	})
}

func (p *player) login(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playLogin](raw)
	if err != nil {
		return err
	}
	return p.st.View(ctx, func(tx *store.Tx) error {
		c, err := game.Authorize(tx, cmd.Email, cmd.Password)
		if err != nil {
			return err
		}
		res.Player, err = p.playerState(tx, c.ID)
		return err
	})
}

func (p *player) act(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playAct](raw)
	if err != nil {
		return err
	}
	if err := checkTimes(cmd.Times); err != nil {
		return err
	}
	allActions := append([]string{"move", "say", "settle"}, game.AllActionKeys()...)
	if !slices.Contains(allActions, cmd.Action) {
		return fmt.Errorf("%w: action %q: want one of %s", errPlay, cmd.Action, strings.Join(allActions, ", "))
	}
	if cmd.Item != "" && cmd.Item != "fist" && p.data.Items[cmd.Item] == nil {
		return fmt.Errorf("%w: item %q: no such key", errPlay, cmd.Item)
	}
	if cmd.Recipe != "" && p.data.Items[cmd.Recipe] == nil {
		return fmt.Errorf("%w: recipe %q: no such key", errPlay, cmd.Recipe)
	}
	if cmd.Building != "" && p.data.Buildings[cmd.Building] == nil {
		return fmt.Errorf("%w: building %q: no such key", errPlay, cmd.Building)
	}

	met := cmd.Until == ""
	err = p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		times := 1
		if cmd.Times != 0 || cmd.Until != "" {
			times = cmp.Or(cmd.Times, defaultTimes)
		}

		for range times {
			beforeID, err := latestMsgID(tx, c.ID)
			if err != nil {
				return err
			}

			var actionRes game.ActionResult
			var synthOutcome string
			// Each iteration runs in its own savepoint, so a refusal undoes only
			// its own partial writes and the iterations before it are kept.
			err = tx.Savepoint(func() error {
				switch cmd.Action {
				case "move":
					dir, err := resolveMoveDir(cmd.Dir, cmd.X, cmd.Y, cmd.Z)
					if err != nil {
						return err
					}
					if err := game.Move(tx, p.data, res.Now, c.ID, dir); err != nil {
						return err
					}
					synthOutcome = moveOutcome(dir)

				case "say":
					chatText, err := buildSayText(cmd.Option, cmd.Text, cmd.Message, cmd.Target)
					if err != nil {
						return err
					}
					if err := game.ParseAndSendChat(tx, res.Now, p.rand, c.ID, chatText); err != nil {
						return err
					}

				case "settle":
					name := cmp.Or(cmd.Text, cmd.Message)
					if _, err := game.FoundSettlement(tx, p.data, res.Now, p.rand, c.ID, name); err != nil {
						return err
					}

				default:
					targetID := 0
					if cmd.Target != nil {
						targetID, err = p.resolveTarget(tx, c, cmd.Target)
						if err != nil {
							return err
						}
					}
					qty := cmp.Or(cmd.Quantity, cmd.Count, cmd.Number)
					recipe := cmd.Recipe
					if recipe == "" && cmd.Action == "craft" {
						recipe = cmd.Item
					}
					params := game.ActionParams{
						Item:     cmd.Item,
						TargetID: targetID,
						Quantity: qty,
						Count:    qty,
						Recipe:   recipe,
						Building: cmd.Building,
						Message:  cmp.Or(cmd.Message, cmd.Text),
					}
					actionRes, err = game.ExecuteAction(tx, p.data, res.Now, p.rand, c.ID, cmd.Action, params)
					if err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				msg, refused := game.AsUserError(err)
				if !refused || res.Times == 0 {
					return err
				}
				// A refusal ends the loop; keep what the earlier iterations did.
				p.refused, res.Outcome, res.HTML, res.Redirect = msg, msg, "", ""
				break
			}

			res.Times++
			res.Redirect = actionRes.Redirect
			htm, txt, err := p.newMessagesHTML(tx, c.ID, beforeID, res.Now)
			if err != nil {
				return err
			}
			if txt == "" && synthOutcome != "" {
				txt = synthOutcome
			}
			if txt == "" && actionRes.Redirect != "" {
				txt = actionRes.Redirect
			}
			res.HTML, res.Outcome = htm, txt

			if cmd.Until != "" && strings.Contains(res.Outcome, cmd.Until) {
				met = true
				break
			}
			if c, err = tx.CharacterByID(c.ID); err != nil {
				return err
			}
		}

		// An unmet "until" is reported after the transaction commits, so the
		// actions that did happen are kept.
		if cmd.Times == 0 && cmd.Until == "" {
			res.Times = 0
		}
		return nil
	})
	if err != nil {
		return err
	}
	// A refusal that ended the loop can satisfy "expect_error"; otherwise an
	// unmet "until" fails the command.
	if !met && (p.refused == "" || cmd.ExpectError == "") {
		return fmt.Errorf("%w: after %d times the outcome is %q, without %q", errExpect, res.Times, res.Outcome, cmd.Until)
	}
	return res.expect(cmd.Expect)
}

func resolveMoveDir(dir string, dx, dy, dz int) (string, error) {
	if dir != "" {
		return strings.ToLower(strings.TrimSpace(dir)), nil
	}
	if dz > 0 {
		return "enter", nil
	}
	if dz < 0 {
		return "exit", nil
	}
	switch [2]int{dx, dy} {
	case [2]int{-1, -1}:
		return "nw", nil
	case [2]int{0, -1}:
		return "n", nil
	case [2]int{1, -1}:
		return "ne", nil
	case [2]int{-1, 0}:
		return "w", nil
	case [2]int{1, 0}:
		return "e", nil
	case [2]int{-1, 1}:
		return "sw", nil
	case [2]int{0, 1}:
		return "s", nil
	case [2]int{1, 1}:
		return "se", nil
	default:
		return "", fmt.Errorf("%w: move: want dir or unit x/y/z offset", errPlay)
	}
}

func moveOutcome(dir string) string {
	switch dir {
	case "enter":
		return "You head inside."
	case "exit":
		return "You head outside."
	case "n":
		return "You head North."
	case "ne":
		return "You head Northeast."
	case "e":
		return "You head East."
	case "se":
		return "You head Southeast."
	case "s":
		return "You head South."
	case "sw":
		return "You head Southwest."
	case "w":
		return "You head West."
	case "nw":
		return "You head Northwest."
	default:
		return "You move " + dir + "."
	}
}

func buildSayText(option, text, message string, target *playTarget) (string, error) {
	body := cmp.Or(text, message)
	if body == "" {
		return "", fmt.Errorf("%w: say: text is required", errPlay)
	}
	if strings.HasPrefix(body, "/") {
		return body, nil
	}
	switch strings.ToLower(strings.TrimSpace(option)) {
	case "", "say":
		return "/say " + body, nil
	case "shout":
		return "/shout " + body, nil
	case "emote", "me":
		return "/me " + body, nil
	case "ooc":
		return "/ooc " + body, nil
	case "settlement", "g":
		return "/g " + body, nil
	case "whisper", "w":
		name := ""
		if target != nil {
			name = cmp.Or(target.User, target.Raw)
		}
		if name == "" {
			return "", fmt.Errorf("%w: whisper requires target user", errPlay)
		}
		return "/w @" + name + " " + body, nil
	default:
		return "", fmt.Errorf("%w: say option %q: want say, shout, whisper, emote, ooc, or settlement", errPlay, option)
	}
}

func (p *player) resolveTarget(tx *store.Tx, actor *store.Character, pt *playTarget) (int, error) {
	if pt.Raw != "" {
		if id, ok := p.creatures[pt.Raw]; ok {
			return id, nil
		}
		if c, err := game.LookupPlayer(tx, pt.Raw); err == nil {
			return c.ID, nil
		} else if !errors.Is(err, store.ErrNotFound) {
			return 0, err
		}
		if id, ok, err := findCreatureOnTile(tx, actor, pt.Raw); err != nil {
			return 0, err
		} else if ok {
			return id, nil
		}
		return 0, fmt.Errorf("target %q: %w", pt.Raw, store.ErrNotFound)
	}

	set := 0
	for _, is := range []bool{pt.User != "", pt.Creature != 0, pt.Animal != 0, pt.Alias != "", pt.Kind != ""} {
		if is {
			set++
		}
	}
	if set != 1 {
		return 0, fmt.Errorf("%w: target: want one of user, creature, animal, alias, or kind", errPlay)
	}
	switch {
	case pt.User != "":
		c, err := game.LookupPlayer(tx, pt.User)
		if err != nil {
			return 0, fmt.Errorf("target %q: %w", pt.User, err)
		}
		return c.ID, nil
	case pt.Creature != 0:
		return pt.Creature, nil
	case pt.Animal != 0:
		return pt.Animal, nil
	case pt.Alias != "":
		id, ok := p.creatures[pt.Alias]
		if !ok {
			return 0, fmt.Errorf("target alias %q: %w", pt.Alias, store.ErrNotFound)
		}
		return id, nil
	default:
		id, ok, err := findCreatureOnTile(tx, actor, pt.Kind)
		if err != nil {
			return 0, err
		}
		if !ok {
			return 0, fmt.Errorf("target kind %q on (%d,%d): %w", pt.Kind, actor.X, actor.Y, store.ErrNotFound)
		}
		return id, nil
	}
}

func findCreatureOnTile(tx *store.Tx, actor *store.Character, kind string) (int, bool, error) {
	chars, err := tx.CharactersAt(actor.X, actor.Y, actor.Z)
	if err != nil {
		return 0, false, err
	}
	for _, ch := range chars {
		if ch.IsCreature && (strings.EqualFold(ch.CreatureType, kind) || strings.EqualFold(ch.Name, kind)) {
			return ch.ID, true, nil
		}
	}
	return 0, false, nil
}

func (p *player) look(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playLook](raw)
	if err != nil {
		return err
	}
	if cmd.As == "" {
		return fmt.Errorf(`%w: "as" names no player`, errPlay)
	}
	return p.st.View(ctx, func(tx *store.Tx) error {
		c, err := game.LookupPlayer(tx, cmd.As)
		if err != nil {
			return fmt.Errorf("player %q: %w", cmd.As, err)
		}
		if res.Player, err = p.playerState(tx, c.ID); err != nil {
			return err
		}
		if res.Scene, err = p.sceneState(tx, c.ID, res.Now); err != nil {
			return err
		}
		if cmd.Expect != "" {
			seen := []string{res.Scene.Description, res.Scene.Writing, res.Scene.Settlement, res.Scene.Region, res.Scene.Terrain}
			seen = append(seen, res.Scene.Messages...)
			if !slices.ContainsFunc(seen, func(s string) bool { return strings.Contains(s, cmd.Expect) }) {
				return fmt.Errorf("%w: nothing %s sees has %q in it: %q", errExpect, c.Name, cmd.Expect, seen)
			}
		}
		return nil
	})
}

// --- Pathfinding & Multi-step gameplay helpers (walk, forage, hunt) ---

type coord struct{ x, y int }

type stepEdge struct {
	dx, dy int
	dir    string
}

var compass = [...]stepEdge{
	{0, -1, "n"},
	{1, -1, "ne"},
	{1, 0, "e"},
	{1, 1, "se"},
	{0, 1, "s"},
	{-1, 1, "sw"},
	{-1, 0, "w"},
	{-1, -1, "nw"},
}

type pqItem struct {
	pt   coord
	cost float64
}

type pqHeap []pqItem

func (h pqHeap) Len() int { return len(h) }
func (h pqHeap) Less(i, j int) bool {
	if h[i].cost != h[j].cost {
		return h[i].cost < h[j].cost
	}
	if h[i].pt.x != h[j].pt.x {
		return h[i].pt.x < h[j].pt.x
	}
	return h[i].pt.y < h[j].pt.y
}
func (h pqHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *pqHeap) Push(x any)   { *h = append(*h, x.(pqItem)) }
func (h *pqHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

// route finds the least-AP path from c's position to (toX, toY) using the game's
// own CostToEnter rules (weight, skills, season, cliffs, deep water, buildings).
func (p *player) route(tx *store.Tx, c *store.Character, now time.Time, toX, toY int) ([]stepEdge, error) {
	from, to := coord{c.X, c.Y}, coord{toX, toY}
	if from == to {
		return nil, nil
	}
	lo := coord{min(from.x, to.x) - routeMargin, min(from.y, to.y) - routeMargin}
	hi := coord{max(from.x, to.x) + routeMargin, max(from.y, to.y) + routeMargin}

	rawTiles, err := tx.TilesInRect(lo.x, hi.x, lo.y, hi.y, 0)
	if err != nil {
		return nil, err
	}
	tiles := make(map[coord]*store.Tile, len(rawTiles))
	for _, t := range rawTiles {
		tiles[coord{t.X, t.Y}] = t
	}
	tileAt := func(pt coord) *store.Tile {
		if t, ok := tiles[pt]; ok {
			return t
		}
		return &store.Tile{X: pt.x, Y: pt.y, Z: 0, Terrain: data.DefaultTerrain}
	}

	skillList, err := tx.CharacterSkills(c.ID)
	if err != nil {
		return nil, err
	}
	skills := make(map[string]bool, len(skillList))
	for _, s := range skillList {
		skills[s] = true
	}
	items, err := tx.CharacterItems(c.ID)
	if err != nil {
		return nil, err
	}
	weight := game.CalculateWeight(p.data, items)
	season := game.Calendar(now).Season

	cost := map[coord]float64{from: 0}
	came := map[coord]coord{}
	cameEdge := map[coord]stepEdge{}
	done := map[coord]bool{}
	pq := &pqHeap{{pt: from, cost: 0}}
	heap.Init(pq)

	found := false
	for pq.Len() > 0 {
		cur := heap.Pop(pq).(pqItem)
		if done[cur.pt] {
			continue
		}
		if cur.pt == to {
			found = true
			break
		}
		done[cur.pt] = true
		fromTile := tileAt(cur.pt)
		for _, e := range compass {
			next := coord{cur.pt.x + e.dx, cur.pt.y + e.dy}
			if done[next] || next.x < lo.x || next.x > hi.x || next.y < lo.y || next.y > hi.y {
				continue
			}
			toTile := tileAt(next)
			_, toTerrain := game.ResolveTileBuildingAndTerrain(p.data, toTile)
			if toTerrain != nil && toTerrain.Blocked {
				continue
			}
			ap, ok := game.CostToEnter(p.data, c, weight, skills, fromTile, toTile, season)
			if !ok {
				continue
			}
			// Ensure strictly positive edge weight for Dijkstra stability.
			stepCost := math.Max(ap, 0.001)
			nc := cur.cost + stepCost
			if prev, seen := cost[next]; !seen || nc < prev-1e-9 {
				cost[next] = nc
				came[next] = cur.pt
				cameEdge[next] = e
				heap.Push(pq, pqItem{pt: next, cost: nc})
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("%w: %s has no way from %d,%d to %d,%d", errStuck, c.Name, from.x, from.y, to.x, to.y)
	}

	var path []stepEdge
	for pt := to; pt != from; pt = came[pt] {
		path = append(path, cameEdge[pt])
	}
	slices.Reverse(path)
	return path, nil
}

func stepMove(tx *store.Tx, d *data.Data, now time.Time, c *store.Character, dir string) (*store.Character, error) {
	if err := game.Move(tx, d, now, c.ID, dir); err != nil {
		if msg, ok := game.AsUserError(err); ok {
			return nil, fmt.Errorf("%w: %s cannot move %s from %d,%d: %s", errStuck, c.Name, dir, c.X, c.Y, msg)
		}
		return nil, err
	}
	return tx.CharacterByID(c.ID)
}

func (p *player) walk(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playWalk](raw)
	if err != nil {
		return err
	}
	return p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		if c.Z != 0 {
			return fmt.Errorf("%w: %s is inside a building", errStuck, c.Name)
		}
		path, err := p.route(tx, c, res.Now, cmd.X, cmd.Y)
		if err != nil {
			return err
		}
		for _, e := range path {
			if c, err = stepMove(tx, p.data, res.Now, c, e.dir); err != nil {
				return err
			}
			res.Times++
		}
		return nil
	})
}

func (p *player) forage(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playForage](raw)
	if err != nil {
		return err
	}
	if err := checkTimes(cmd.Times); err != nil {
		return err
	}
	if len(cmd.UntilHas) == 0 {
		return fmt.Errorf(`%w: forage: "until_has" names no item`, errPlay)
	}
	for id, n := range cmd.UntilHas {
		if p.data.Items[id] == nil {
			return fmt.Errorf("%w: item %q: no such key", errPlay, id)
		}
		if n <= 0 {
			return fmt.Errorf("%w: forage %q: want positive amount", errPlay, id)
		}
	}
	for _, id := range cmd.Drop {
		if p.data.Items[id] == nil {
			return fmt.Errorf("%w: item %q: no such key", errPlay, id)
		}
	}

	limit := cmp.Or(cmd.Times, defaultForage)
	season := game.Calendar(res.Now).Season

	return p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		if c.Z != 0 {
			return fmt.Errorf("%w: %s is inside a building", errStuck, c.Name)
		}
		startTile, err := tileOrDefault(tx, c.X, c.Y, 0)
		if err != nil {
			return err
		}
		preferredTerrain := startTile.Terrain

		dropUnwanted := func(c *store.Character) error {
			inv, err := itemCountMap(tx, c.ID)
			if err != nil {
				return err
			}
			caps := maps.Clone(cmd.UntilHas)
			for _, id := range cmd.Drop {
				caps[id] = 0
			}
			for _, id := range slices.Sorted(maps.Keys(caps)) {
				if excess := inv[id] - caps[id]; excess > 0 {
					for excess > 0 {
						batch := min(excess, 50)
						if _, err := game.ExecuteAction(tx, p.data, res.Now, p.rand, c.ID, "drop", game.ActionParams{
							Item:     id,
							Count:    batch,
							Quantity: batch,
						}); err != nil {
							return err
						}
						excess -= batch
					}
				}
			}
			return nil
		}

		for res.Times < limit {
			inv, err := itemCountMap(tx, c.ID)
			if err != nil {
				return err
			}
			missing := map[string]bool{}
			for id, n := range cmd.UntilHas {
				if inv[id] < n {
					missing[id] = true
				}
			}
			if len(missing) == 0 {
				return dropUnwanted(c)
			}

			tile, err := tileOrDefault(tx, c.X, c.Y, 0)
			if err != nil {
				return err
			}
			if p.tileYieldsAny(tile, season, missing) && tile.Searches < 6 {
				beforeID, err := latestMsgID(tx, c.ID)
				if err != nil {
					return err
				}
				if _, err := game.ExecuteAction(tx, p.data, res.Now, p.rand, c.ID, "search", game.ActionParams{}); err != nil {
					if msg, ok := game.AsUserError(err); ok {
						return fmt.Errorf("%w: %s cannot search (%.1f AP, %d hp): %s", errStuck, c.Name, c.AP(), c.HP, msg)
					}
					return err
				}
				res.Times++
				htm, txt, err := p.newMessagesHTML(tx, c.ID, beforeID, res.Now)
				if err != nil {
					return err
				}
				res.HTML, res.Outcome = htm, txt
			} else {
				// Drop unwanted/surplus items before leaving this tile so we never
				// re-pick them up as abandoned loot while still searching here.
				if err := dropUnwanted(c); err != nil {
					return err
				}
				dest, err := p.freshForageTile(tx, c, res.Now, season, preferredTerrain, missing)
				if err != nil {
					// If no fresher tile exists, keep searching here while anything remains.
					if p.tileYieldsAny(tile, season, missing) {
						beforeID, berr := latestMsgID(tx, c.ID)
						if berr != nil {
							return berr
						}
						if _, aerr := game.ExecuteAction(tx, p.data, res.Now, p.rand, c.ID, "search", game.ActionParams{}); aerr != nil {
							if msg, ok := game.AsUserError(aerr); ok {
								return fmt.Errorf("%w: %s cannot search (%.1f AP, %d hp): %s", errStuck, c.Name, c.AP(), c.HP, msg)
							}
							return aerr
						}
						res.Times++
						htm, txt, herr := p.newMessagesHTML(tx, c.ID, beforeID, res.Now)
						if herr != nil {
							return herr
						}
						res.HTML, res.Outcome = htm, txt
					} else {
						return err
					}
				} else {
					path, err := p.route(tx, c, res.Now, dest.x, dest.y)
					if err != nil {
						return err
					}
					for _, e := range path {
						if res.Times >= limit {
							break
						}
						if c, err = stepMove(tx, p.data, res.Now, c, e.dir); err != nil {
							return err
						}
						res.Times++
					}
				}
			}

			if c, err = tx.CharacterByID(c.ID); err != nil {
				return err
			}
		}
		return fmt.Errorf("%w: after %d actions %s does not carry it all", errExpect, res.Times, c.Name)
	})
}

func (p *player) tileYieldsAny(tile *store.Tile, season data.Season, missing map[string]bool) bool {
	if tile == nil {
		return false
	}
	_, resTerrain := game.ResolveTileBuildingAndTerrain(p.data, tile)
	if resTerrain == nil || len(resTerrain.SearchOdds) == 0 {
		return false
	}
	baseTerrain := p.data.Terrains[tile.Terrain]
	if baseTerrain == nil {
		baseTerrain = resTerrain
	}
	odds := game.DefineLootTable(baseTerrain.SearchOdds, tile.Searches, !baseTerrain.SearchNoDiminishing)
	for id := range missing {
		v := odds[id]
		if v <= 0 {
			continue
		}
		if it := p.data.Items[id]; it != nil {
			v = it.ModifySearchOdds(season, v)
		}
		if v > 0 {
			return true
		}
	}
	return false
}

func (p *player) freshForageTile(tx *store.Tx, c *store.Character, now time.Time, season data.Season, preferredTerrain string, missing map[string]bool) (coord, error) {
	tiles, err := tx.TilesInRect(c.X-forageReach, c.X+forageReach, c.Y-forageReach, c.Y+forageReach, 0)
	if err != nil {
		return coord{}, err
	}
	byCoord := make(map[coord]*store.Tile, len(tiles))
	for _, t := range tiles {
		byCoord[coord{t.X, t.Y}] = t
	}

	// Prefer the closest tile of preferredTerrain first, then any yielding tile.
	for _, matchTerrain := range []bool{true, false} {
		for r := 1; r <= forageReach; r++ {
			for y := c.Y - r; y <= c.Y+r; y++ {
				for x := c.X - r; x <= c.X+r; x++ {
					if max(abs(x-c.X), abs(y-c.Y)) != r {
						continue
					}
					t := byCoord[coord{x, y}]
					if t == nil {
						continue
					}
					if matchTerrain && t.Terrain != preferredTerrain {
						continue
					}
					if !p.tileYieldsAny(t, season, missing) || t.Searches >= 6 {
						continue
					}
					if _, err := p.route(tx, c, now, x, y); err == nil {
						return coord{x, y}, nil
					}
				}
			}
		}
	}
	return coord{}, fmt.Errorf("%w: nothing left to search within %d tiles of %d,%d", errStuck, forageReach, c.X, c.Y)
}

func (p *player) hunt(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playHunt](raw)
	if err != nil {
		return err
	}
	if err := checkTimes(cmd.Times); err != nil {
		return err
	}
	if (cmd.Creature == "") == (cmd.Animal == "") {
		return fmt.Errorf("%w: hunt: want one of creature and animal", errPlay)
	}
	kindID := cmp.Or(cmd.Creature, cmd.Animal)
	kind := p.data.Creatures[kindID]
	if kind == nil {
		return fmt.Errorf("%w: creature %q: no such key", errPlay, kindID)
	}
	weaponID := cmp.Or(cmd.Item, "fist")
	if weaponID != "fist" && p.data.Items[weaponID] == nil {
		return fmt.Errorf("%w: item %q: no such key", errPlay, weaponID)
	}
	limit := cmp.Or(cmd.Times, defaultForage)

	return p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		if c.Z != 0 {
			return fmt.Errorf("%w: %s is inside a building", errStuck, c.Name)
		}
		all, err := tx.AllCreatures()
		if err != nil {
			return err
		}
		away := func(a *store.Character) int { return max(abs(a.X-c.X), abs(a.Y-c.Y)) }
		var prey *store.Character
		for _, a := range all {
			if a.CreatureType == kind.ID && a.Z == 0 && (prey == nil || away(a) < away(prey) || (away(a) == away(prey) && a.ID < prey.ID)) {
				prey = a
			}
		}
		if prey == nil {
			return fmt.Errorf("%w: there is no %s to hunt", errStuck, kind.ID)
		}

		preyID := prey.ID
		for res.Times < limit {
			prey, err = tx.CharacterByID(preyID)
			if errors.Is(err, store.ErrNotFound) {
				return nil // killed
			}
			if err != nil {
				return fmt.Errorf("the %s: %w", kind.ID, err)
			}
			if prey.X != c.X || prey.Y != c.Y {
				path, err := p.route(tx, c, res.Now, prey.X, prey.Y)
				if err != nil {
					return err
				}
				for _, e := range path {
					if res.Times >= limit {
						break
					}
					if c, err = stepMove(tx, p.data, res.Now, c, e.dir); err != nil {
						return err
					}
					res.Times++
				}
				continue
			}

			beforeID, err := latestMsgID(tx, c.ID)
			if err != nil {
				return err
			}
			if _, err := game.ExecuteAction(tx, p.data, res.Now, p.rand, c.ID, "attack_player", game.ActionParams{
				TargetID: preyID,
				Item:     weaponID,
			}); err != nil {
				if msg, ok := game.AsUserError(err); ok {
					return fmt.Errorf("%w: %s cannot attack %s (%.1f AP, %d hp): %s", errStuck, c.Name, kind.ID, c.AP(), c.HP, msg)
				}
				return err
			}
			res.Times++
			htm, txt, err := p.newMessagesHTML(tx, c.ID, beforeID, res.Now)
			if err != nil {
				return err
			}
			res.HTML, res.Outcome = htm, txt

			if _, err := tx.CharacterByID(preyID); errors.Is(err, store.ErrNotFound) {
				return nil
			} else if err != nil {
				return err
			}
			if c, err = tx.CharacterByID(c.ID); err != nil {
				return err
			}
			if c.HP <= 0 {
				return fmt.Errorf("%w: %s was dazed while hunting %s", errStuck, c.Name, kind.ID)
			}
		}
		return fmt.Errorf("%w: after %d actions the %s lives", errExpect, res.Times, kind.ID)
	})
}

func (p *player) chat(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playChat](raw)
	if err != nil {
		return err
	}
	err = p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		beforeID, err := latestMsgID(tx, c.ID)
		if err != nil {
			return err
		}
		if err := game.ParseAndSendChat(tx, res.Now, p.rand, c.ID, cmd.Text); err != nil {
			return err
		}
		htm, txt, err := p.newMessagesHTML(tx, c.ID, beforeID, res.Now)
		if err != nil {
			return err
		}
		res.HTML, res.Outcome = htm, txt
		return nil
	})
	if err != nil {
		return err
	}
	return res.expect(cmd.Expect)
}

func (p *player) settle(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playSettle](raw)
	if err != nil {
		return err
	}
	err = p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		beforeID, err := latestMsgID(tx, c.ID)
		if err != nil {
			return err
		}
		if _, err := game.FoundSettlement(tx, p.data, res.Now, p.rand, c.ID, cmd.Name); err != nil {
			return err
		}
		htm, txt, err := p.newMessagesHTML(tx, c.ID, beforeID, res.Now)
		if err != nil {
			return err
		}
		res.HTML, res.Outcome = htm, txt
		return nil
	})
	if err != nil {
		return err
	}
	return res.expect(cmd.Expect)
}

func (p *player) skill(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playSkill](raw)
	if err != nil {
		return err
	}
	if (cmd.Buy == "") == (cmd.Sell == "") {
		return fmt.Errorf("%w: skill: want one of buy and sell", errPlay)
	}
	skillID := cmd.Buy + cmd.Sell
	if p.data.Skills[skillID] == nil {
		return fmt.Errorf("%w: skill %q: no such key", errPlay, skillID)
	}
	err = p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		beforeID, err := latestMsgID(tx, c.ID)
		if err != nil {
			return err
		}
		if cmd.Buy != "" {
			if err := game.BuySkill(tx, p.data, res.Now, p.rand, c.ID, skillID); err != nil {
				return err
			}
		} else {
			if err := game.SellSkill(tx, p.data, res.Now, p.rand, c.ID, skillID); err != nil {
				return err
			}
		}
		htm, txt, err := p.newMessagesHTML(tx, c.ID, beforeID, res.Now)
		if err != nil {
			return err
		}
		res.HTML, res.Outcome = htm, txt
		return nil
	})
	if err != nil {
		return err
	}
	return res.expect(cmd.Expect)
}

func (p *player) vote(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playVote](raw)
	if err != nil {
		return err
	}
	err = p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		candidate, err := game.LookupPlayer(tx, cmd.Candidate)
		if err != nil {
			return fmt.Errorf("candidate %q: %w", cmd.Candidate, err)
		}
		settlementID := c.SettlementID
		if cmd.Settlement != "" {
			s, err := lookupSettlement(tx, cmd.Settlement)
			if err != nil {
				return err
			}
			settlementID = s.ID
		}
		if settlementID == 0 {
			return &game.UserError{Msg: "You are not currently a member of any settlement."}
		}
		beforeID, err := latestMsgID(tx, c.ID)
		if err != nil {
			return err
		}
		if err := game.VoteForMember(tx, res.Now, p.rand, settlementID, c.ID, candidate.ID); err != nil {
			return err
		}
		htm, txt, err := p.newMessagesHTML(tx, c.ID, beforeID, res.Now)
		if err != nil {
			return err
		}
		res.HTML, res.Outcome = htm, txt
		return nil
	})
	if err != nil {
		return err
	}
	return res.expect(cmd.Expect)
}

var settlementEdits = []string{
	"allow_new_users", "open", "description", "image", "image_url",
	"motto", "name", "title", "leader_title", "member_title",
	"provisional_title", "website", "website_url",
}

func (p *player) settlement(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playSettlement](raw)
	if err != nil {
		return err
	}
	if cmd.Set != "" && !slices.Contains(settlementEdits, cmd.Set) {
		return fmt.Errorf("%w: set %q: want one of %s", errPlay, cmd.Set, strings.Join(settlementEdits, ", "))
	}
	return p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		s, err := lookupSettlement(tx, cmd.Name)
		if err != nil {
			return err
		}
		if s.LeaderID != c.ID {
			return fmt.Errorf("%w: %s is not the leader of %s", errStuck, c.Name, s.Name)
		}
		req := game.UpdateSettlementProfileRequest{
			Name:             s.Name,
			Description:      s.Description,
			ImageURL:         s.ImageURL,
			Motto:            s.Motto,
			LeaderTitle:      s.LeaderTitle,
			MemberTitle:      s.MemberTitle,
			ProvisionalTitle: s.ProvisionalTitle,
			WebsiteURL:       s.WebsiteURL,
			Open:             s.Open,
		}
		if cmd.Set != "" {
			switch cmd.Set {
			case "allow_new_users", "open":
				req.Open = cmd.Value == "1" || strings.EqualFold(cmd.Value, "true")
			case "description":
				req.Description = cmd.Value
			case "image", "image_url":
				req.ImageURL = cmd.Value
			case "motto":
				req.Motto = cmd.Value
			case "name":
				req.Name = cmd.Value
			case "title", "leader_title":
				req.LeaderTitle = cmd.Value
			case "member_title":
				req.MemberTitle = cmd.Value
			case "provisional_title":
				req.ProvisionalTitle = cmd.Value
			case "website", "website_url":
				req.WebsiteURL = cmd.Value
			}
		}
		if cmd.NewName != nil {
			req.Name = *cmd.NewName
		}
		if cmd.Description != nil {
			req.Description = *cmd.Description
		}
		if cmd.ImageURL != nil {
			req.ImageURL = *cmd.ImageURL
		}
		if cmd.Motto != nil {
			req.Motto = *cmd.Motto
		}
		if cmd.LeaderTitle != nil {
			req.LeaderTitle = *cmd.LeaderTitle
		}
		if cmd.MemberTitle != nil {
			req.MemberTitle = *cmd.MemberTitle
		}
		if cmd.ProvisionalTitle != nil {
			req.ProvisionalTitle = *cmd.ProvisionalTitle
		}
		if cmd.WebsiteURL != nil {
			req.WebsiteURL = *cmd.WebsiteURL
		}
		if cmd.Open != nil {
			req.Open = *cmd.Open
		}
		return game.UpdateSettlementProfile(tx, s.ID, req)
	})
}

func (p *player) promote(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playPromote](raw)
	if err != nil {
		return err
	}
	err = p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		target, err := game.LookupPlayer(tx, cmd.Target)
		if err != nil {
			return fmt.Errorf("target %q: %w", cmd.Target, err)
		}
		settlementID := c.SettlementID
		if cmd.Settlement != "" {
			s, err := lookupSettlement(tx, cmd.Settlement)
			if err != nil {
				return err
			}
			settlementID = s.ID
		}
		if settlementID == 0 {
			return &game.UserError{Msg: "You are not currently a member of any settlement."}
		}
		beforeID, err := latestMsgID(tx, c.ID)
		if err != nil {
			return err
		}
		if err := game.PromoteMember(tx, res.Now, p.rand, settlementID, c.ID, target.ID); err != nil {
			return err
		}
		htm, txt, err := p.newMessagesHTML(tx, c.ID, beforeID, res.Now)
		if err != nil {
			return err
		}
		res.HTML, res.Outcome = htm, txt
		return nil
	})
	if err != nil {
		return err
	}
	return res.expect(cmd.Expect)
}

func (p *player) evict(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playEvict](raw)
	if err != nil {
		return err
	}
	err = p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		target, err := game.LookupPlayer(tx, cmd.Target)
		if err != nil {
			return fmt.Errorf("target %q: %w", cmd.Target, err)
		}
		settlementID := c.SettlementID
		if cmd.Settlement != "" {
			s, err := lookupSettlement(tx, cmd.Settlement)
			if err != nil {
				return err
			}
			settlementID = s.ID
		}
		if settlementID == 0 {
			return &game.UserError{Msg: "You are not currently a member of any settlement."}
		}
		beforeID, err := latestMsgID(tx, c.ID)
		if err != nil {
			return err
		}
		if err := game.EvictMember(tx, res.Now, p.rand, settlementID, c.ID, target.ID); err != nil {
			return err
		}
		htm, txt, err := p.newMessagesHTML(tx, c.ID, beforeID, res.Now)
		if err != nil {
			return err
		}
		res.HTML, res.Outcome = htm, txt
		return nil
	})
	if err != nil {
		return err
	}
	return res.expect(cmd.Expect)
}

func (p *player) leaveSettlement(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playLeaveSettlement](raw)
	if err != nil {
		return err
	}
	err = p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		settlementID := c.SettlementID
		if cmd.Settlement != "" {
			s, err := lookupSettlement(tx, cmd.Settlement)
			if err != nil {
				return err
			}
			settlementID = s.ID
		}
		if settlementID == 0 {
			return &game.UserError{Msg: "You are not currently a member of any settlement."}
		}
		beforeID, err := latestMsgID(tx, c.ID)
		if err != nil {
			return err
		}
		if err := game.LeaveSettlement(tx, res.Now, p.rand, settlementID, c.ID); err != nil {
			return err
		}
		htm, txt, err := p.newMessagesHTML(tx, c.ID, beforeID, res.Now)
		if err != nil {
			return err
		}
		res.HTML, res.Outcome = htm, txt
		return nil
	})
	if err != nil {
		return err
	}
	return res.expect(cmd.Expect)
}

func (p *player) profile(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playProfile](raw)
	if err != nil {
		return err
	}
	return p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		return game.UpdateProfile(tx, p.data, c.ID, game.UpdateProfileRequest{
			Bio:      cmd.Bio,
			ImageURL: cmd.ImageURL,
			Title:    cmd.Title,
		})
	})
}

func (p *player) tick(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playTick](raw)
	if err != nil {
		return err
	}
	if err := checkTimes(cmd.Times); err != nil {
		return err
	}
	if !slices.Contains(game.AllTickGroups, cmd.Group) {
		return fmt.Errorf("%w: tick %q: %w", errPlay, cmd.Group, game.ErrUnknownTickGroup)
	}
	times := cmp.Or(cmd.Times, 1)
	for range times {
		rep, err := game.RunTick(ctx, p.st, p.data, res.Now, p.rand, cmd.Group)
		if err != nil {
			return err
		}
		res.Changed = append(res.Changed, formatTickSummary(rep))
	}
	if cmd.Times > 0 {
		res.Times = times
	}
	return nil
}

func formatTickSummary(rep game.TickReport) string {
	switch rep.Group {
	case game.TickAP:
		return fmt.Sprintf("ap: recovered=%d creatures_moved=%d", rep.APRecovered, rep.CreaturesMoved)
	case game.TickHourly:
		return fmt.Sprintf("hourly: promoted=%d campfires=%d/%d drowned=%d",
			rep.MembersPromoted, rep.CampfiresDiminished, rep.CampfiresDestroyed, rep.PlayersDrowned)
	default:
		return fmt.Sprintf("day: elections=%d fields=%d spawned=%d tiles=%d rotted=%d storms=%d/%d decayed=%d autoeat=%d hungered=%d",
			rep.ElectionsChanged, rep.FieldsGrown, rep.CreaturesSpawned, rep.TilesGrown,
			rep.FoodRotted, rep.StormBuildingsHit, rep.StormBuildingsDestroyed,
			rep.ItemsDecayed, rep.PlayersAutoAte, rep.PlayersHungered)
	}
}

func (p *player) admin(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playAdmin](raw)
	if err != nil {
		return err
	}
	names := append([]string(nil), cmd.Players...)
	if cmd.Player != "" {
		names = append(names, cmd.Player)
	}
	if len(names) == 0 {
		return fmt.Errorf("%w: admin %s: no players named", errPlay, cmd.Task)
	}
	return p.st.Update(ctx, func(tx *store.Tx) error {
		for _, name := range names {
			switch cmd.Task {
			case "grant-ap":
				c, err := game.AdminGrantAP(tx, name)
				if err != nil {
					return fmt.Errorf("player %q: %w", name, err)
				}
				res.Changed = append(res.Changed, fmt.Sprintf("%s has %.0f AP", c.Name, c.AP()))
			case "set-dev":
				c, err := game.AdminSetDeveloper(tx, name, true)
				if err != nil {
					return fmt.Errorf("player %q: %w", name, err)
				}
				res.Changed = append(res.Changed, c.Name+" is developer")
			case "unset-dev":
				c, err := game.AdminSetDeveloper(tx, name, false)
				if err != nil {
					return fmt.Errorf("player %q: %w", name, err)
				}
				res.Changed = append(res.Changed, c.Name+" is not developer")
			case "ban":
				c, err := game.AdminSetBanned(tx, name, true)
				if err != nil {
					return fmt.Errorf("player %q: %w", name, err)
				}
				res.Changed = append(res.Changed, c.Name+" is banned")
			case "unban":
				c, err := game.AdminSetBanned(tx, name, false)
				if err != nil {
					return fmt.Errorf("player %q: %w", name, err)
				}
				res.Changed = append(res.Changed, c.Name+" is unbanned")
			case "grant-badge":
				c, err := game.AdminGrantBadge(tx, p.data, res.Now, name, cmd.Badge)
				if err != nil {
					return fmt.Errorf("player %q: %w", name, err)
				}
				res.Changed = append(res.Changed, fmt.Sprintf("%s granted badge %s", c.Name, cmd.Badge))
			case "change-password":
				c, err := game.AdminChangePassword(tx, name, cmd.Password, bcrypt.MinCost)
				if err != nil {
					return fmt.Errorf("player %q: %w", name, err)
				}
				res.Changed = append(res.Changed, c.Name+" password changed")
			default:
				return fmt.Errorf("%w: admin %q: unknown admin task", errPlay, cmd.Task)
			}
		}
		return nil
	})
}

func (p *player) dev(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playDev](raw)
	if err != nil {
		return err
	}
	if p.noCheats {
		return fmt.Errorf("%w: dev %q", errCheatsDisabled, cmd.Task)
	}
	if cmd.Task == "announce" {
		if cmd.Text == "" {
			return fmt.Errorf("%w: dev announce: text is required", errPlay)
		}
		return p.st.Update(ctx, func(tx *store.Tx) error {
			if err := game.DevAnnounce(tx, res.Now, p.rand, cmd.Text); err != nil {
				return err
			}
			res.Changed = append(res.Changed, "announced")
			return nil
		})
	}
	if cmd.Task == "remove_player" {
		if cmd.As == "" {
			return fmt.Errorf(`%w: dev remove_player: "as" names no player`, errPlay)
		}
		return p.st.Update(ctx, func(tx *store.Tx) error {
			c, err := game.LookupPlayer(tx, cmd.As)
			if err != nil {
				return fmt.Errorf("player %q: %w", cmd.As, err)
			}
			if err := game.DevRemovePlayer(tx, c.Slug); err != nil {
				return err
			}
			res.Changed = append(res.Changed, c.Name+" removed")
			return nil
		})
	}

	return p.asPlayer(ctx, cmd.As, res, func(tx *store.Tx, c *store.Character) error {
		switch cmd.Task {
		case "teleport":
			if cmd.X == nil || cmd.Y == nil {
				return fmt.Errorf("%w: dev teleport requires x and y", errPlay)
			}
			z := 0
			if cmd.Z != nil {
				z = *cmd.Z
			}
			if err := game.DevTeleportToCoords(tx, p.data, res.Now, c.ID, *cmd.X, *cmd.Y, z); err != nil {
				return err
			}
			res.Changed = append(res.Changed, fmt.Sprintf("%s teleported to %d,%d,%d", c.Name, *cmd.X, *cmd.Y, z))
		case "give_item":
			if cmd.Item == "" || p.data.Items[cmd.Item] == nil {
				return fmt.Errorf("%w: item %q: no such key", errPlay, cmd.Item)
			}
			qty := cmp.Or(cmd.Count, 1)
			if err := game.DevMaterializeItem(tx, p.data, c.ID, cmd.Item, qty); err != nil {
				return err
			}
			res.Changed = append(res.Changed, fmt.Sprintf("%s given %dx %s", c.Name, qty, cmd.Item))
		case "give_xp":
			if err := tx.GiveXP(c.ID, cmd.Category, cmd.Amount); err != nil {
				return fmt.Errorf("%w: %w", errPlay, err)
			}
			res.Changed = append(res.Changed, fmt.Sprintf("%s given %d %s xp", c.Name, cmd.Amount, cmd.Category))
		case "replenish_ap":
			if err := game.DevReplenishAP(tx, c.ID); err != nil {
				return err
			}
			res.Changed = append(res.Changed, c.Name+" AP replenished")
		case "replenish_hp":
			if err := game.DevReplenishHP(tx, res.Now, c.ID); err != nil {
				return err
			}
			res.Changed = append(res.Changed, c.Name+" HP replenished")
		case "daze":
			if err := game.DevDaze(tx, res.Now, c.ID); err != nil {
				return err
			}
			res.Changed = append(res.Changed, c.Name+" dazed")
		case "spawn_creature":
			if cmd.Creature == "" || p.data.Creatures[cmd.Creature] == nil {
				return fmt.Errorf("%w: creature %q: no such key", errPlay, cmd.Creature)
			}
			id, err := game.DevSpawnCreature(tx, p.data, res.Now, c.ID, cmd.Creature)
			if err != nil {
				return err
			}
			if cmd.Alias != "" {
				p.creatures[cmd.Alias] = id
			}
			res.Changed = append(res.Changed, fmt.Sprintf("spawned %s #%d", cmd.Creature, id))
		case "construct":
			if cmd.Building == "" || p.data.Buildings[cmd.Building] == nil {
				return fmt.Errorf("%w: building %q: no such key", errPlay, cmd.Building)
			}
			if err := game.DevConstructBuilding(tx, p.data, c.ID, cmd.Building); err != nil {
				return err
			}
			res.Changed = append(res.Changed, fmt.Sprintf("constructed %s at %d,%d", cmd.Building, c.X, c.Y))
		case "destroy_building":
			if err := game.DevDestroyBuilding(tx, p.data, res.Now, p.rand, c.ID); err != nil {
				return err
			}
			res.Changed = append(res.Changed, fmt.Sprintf("destroyed building at %d,%d", c.X, c.Y))
		default:
			return fmt.Errorf("%w: dev %q: unknown dev task", errPlay, cmd.Task)
		}
		return nil
	})
}

func (p *player) paint(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playPaint](raw)
	if err != nil {
		return err
	}
	w, h := max(cmd.W, 1), max(cmd.H, 1)
	switch {
	case p.data.Terrains[cmd.Terrain] == nil:
		return fmt.Errorf("%w: terrain %q: no such key", errPlay, cmd.Terrain)
	case cmd.Region != "" && p.data.Regions[cmd.Region] == nil:
		return fmt.Errorf("%w: region %q: no such key", errPlay, cmd.Region)
	case cmd.W < 0 || cmd.H < 0 || w > maxPaint || h > maxPaint || w*h > maxPaint:
		return fmt.Errorf("%w: paint: %d by %d tiles: want 1 to %d tiles", errPlay, cmd.W, cmd.H, maxPaint)
	}
	return p.st.Update(ctx, func(tx *store.Tx) error {
		for y := cmd.Y; y < cmd.Y+h; y++ {
			for x := cmd.X; x < cmd.X+w; x++ {
				if err := game.DevPaintTile(tx, p.data, x, y, cmd.Z, cmd.Terrain, cmd.Region); err != nil {
					return err
				}
			}
		}
		res.Tiles = w * h
		return nil
	})
}

func (p *player) wait(_ context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playWait](raw)
	if err != nil {
		return err
	}
	switch {
	case (cmd.For == "") == (cmd.Until == ""):
		return fmt.Errorf("%w: wait: want one of for and until", errPlay)
	case cmd.Until != "":
		target := data.Season(cmd.Until)
		if !slices.Contains(data.AllSeasons, target) {
			return fmt.Errorf("%w: wait until %q: want a season: %v", errPlay, cmd.Until, data.AllSeasons)
		}
		// Advance to the start of target season (each season is 3 real days).
		// If already in target season, stay where we are.
		for game.Calendar(p.now()).Season != target {
			cur := p.now()
			nextDay := cur.Truncate(24 * time.Hour).Add(24 * time.Hour)
			p.ahead += nextDay.Sub(cur)
		}
	default:
		d, err := time.ParseDuration(cmd.For)
		if err != nil || d < 0 {
			return fmt.Errorf(`%w: wait for %q: want a duration such as "1h"`, errPlay, cmd.For)
		}
		p.ahead += d
	}
	res.Now = p.now()
	return nil
}

func (p *player) clock(_ context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playClock](raw)
	if err != nil {
		return err
	}
	t, err := time.Parse(time.RFC3339, cmd.Now)
	if err != nil {
		return fmt.Errorf("%w: clock %q: %w", errPlay, cmd.Now, err)
	}
	p.start = t.UTC()
	p.ahead = 0
	res.Now = p.now()
	return nil
}

func (p *player) seed(_ context.Context, raw []byte, _ *playResult) error {
	cmd, err := decode[playSeed](raw)
	if err != nil {
		return err
	}
	if cmd.Seed == nil {
		return fmt.Errorf("%w: seed is required", errPlay)
	}
	if *cmd.Seed == 0 {
		p.rand = game.NewRandomRand()
	} else {
		p.rand = game.NewRand(*cmd.Seed)
	}
	return nil
}

// --- Structured Assertions ---

func (p *player) assertPlayer(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playAssertPlayer](raw)
	if err != nil {
		return err
	}
	if cmd.As == "" {
		return fmt.Errorf(`%w: assert_player: "as" names no player`, errPlay)
	}
	return p.st.View(ctx, func(tx *store.Tx) error {
		c, err := game.LookupPlayer(tx, cmd.As)
		if err != nil {
			return fmt.Errorf("player %q: %w", cmd.As, err)
		}
		ps, err := p.playerState(tx, c.ID)
		if err != nil {
			return err
		}
		res.Player = ps

		if cmd.X != nil && c.X != *cmd.X {
			return fmt.Errorf("%w: %s x = %d, want %d", errExpect, c.Name, c.X, *cmd.X)
		}
		if cmd.Y != nil && c.Y != *cmd.Y {
			return fmt.Errorf("%w: %s y = %d, want %d", errExpect, c.Name, c.Y, *cmd.Y)
		}
		if cmd.Z != nil && c.Z != *cmd.Z {
			return fmt.Errorf("%w: %s z = %d, want %d", errExpect, c.Name, c.Z, *cmd.Z)
		}
		if cmd.HP != nil && c.HP != *cmd.HP {
			return fmt.Errorf("%w: %s hp = %d, want %d", errExpect, c.Name, c.HP, *cmd.HP)
		}
		if cmd.HPMin != nil && c.HP < *cmd.HPMin {
			return fmt.Errorf("%w: %s hp = %d, want >= %d", errExpect, c.Name, c.HP, *cmd.HPMin)
		}
		if cmd.HPMax != nil && c.HP > *cmd.HPMax {
			return fmt.Errorf("%w: %s hp = %d, want <= %d", errExpect, c.Name, c.HP, *cmd.HPMax)
		}
		if cmd.APMin != nil && c.AP() < *cmd.APMin {
			return fmt.Errorf("%w: %s ap = %.3f, want >= %.3f", errExpect, c.Name, c.AP(), *cmd.APMin)
		}
		if cmd.APMax != nil && c.AP() > *cmd.APMax {
			return fmt.Errorf("%w: %s ap = %.3f, want <= %.3f", errExpect, c.Name, c.AP(), *cmd.APMax)
		}
		if cmd.Level != nil && c.Level != *cmd.Level {
			return fmt.Errorf("%w: %s level = %d, want %d", errExpect, c.Name, c.Level, *cmd.Level)
		}
		for _, cat := range slices.Sorted(maps.Keys(cmd.XPMin)) {
			want := cmd.XPMin[cat]
			got, ok := ps.XP[cat]
			if !ok {
				return fmt.Errorf("%w: unknown xp category %q", errPlay, cat)
			}
			if got < want {
				return fmt.Errorf("%w: %s %s xp = %d, want >= %d", errExpect, c.Name, cat, got, want)
			}
		}
		if cmd.KillsMin != nil && c.Kills < *cmd.KillsMin {
			return fmt.Errorf("%w: %s kills = %d, want >= %d", errExpect, c.Name, c.Kills, *cmd.KillsMin)
		}
		if cmd.FragsMin != nil && c.Frags < *cmd.FragsMin {
			return fmt.Errorf("%w: %s frags = %d, want >= %d", errExpect, c.Name, c.Frags, *cmd.FragsMin)
		}
		if cmd.DeathsMin != nil && c.Deaths < *cmd.DeathsMin {
			return fmt.Errorf("%w: %s deaths = %d, want >= %d", errExpect, c.Name, c.Deaths, *cmd.DeathsMin)
		}
		if cmd.RevivesMin != nil && c.Revives < *cmd.RevivesMin {
			return fmt.Errorf("%w: %s revives = %d, want >= %d", errExpect, c.Name, c.Revives, *cmd.RevivesMin)
		}
		if cmd.Banned != nil && c.Banned != *cmd.Banned {
			return fmt.Errorf("%w: %s banned = %t, want %t", errExpect, c.Name, c.Banned, *cmd.Banned)
		}
		if cmd.Developer != nil && c.Developer != *cmd.Developer {
			return fmt.Errorf("%w: %s developer = %t, want %t", errExpect, c.Name, c.Developer, *cmd.Developer)
		}
		if cmd.Settlement != "" {
			if cmd.Settlement == "none" {
				if c.SettlementID != 0 {
					return fmt.Errorf("%w: %s settlement = %q, want none", errExpect, c.Name, ps.Settlement)
				}
			} else {
				s, err := lookupSettlement(tx, cmd.Settlement)
				if err != nil {
					return err
				}
				if c.SettlementID != s.ID {
					return fmt.Errorf("%w: %s settlement_id = %d, want %d (%s)", errExpect, c.Name, c.SettlementID, s.ID, s.Name)
				}
			}
		}
		if cmd.HasSkill != "" && !slices.Contains(ps.Skills, cmd.HasSkill) {
			return fmt.Errorf("%w: %s missing skill %q", errExpect, c.Name, cmd.HasSkill)
		}
		if cmd.LacksSkill != "" && slices.Contains(ps.Skills, cmd.LacksSkill) {
			return fmt.Errorf("%w: %s unexpectedly has skill %q", errExpect, c.Name, cmd.LacksSkill)
		}
		if cmd.HasItem != "" {
			got := ps.Inventory[cmd.HasItem]
			switch {
			case cmd.ItemCount != nil && got != *cmd.ItemCount:
				return fmt.Errorf("%w: %s item %q count = %d, want %d", errExpect, c.Name, cmd.HasItem, got, *cmd.ItemCount)
			case cmd.ItemMin != nil && got < *cmd.ItemMin:
				return fmt.Errorf("%w: %s item %q count = %d, want >= %d", errExpect, c.Name, cmd.HasItem, got, *cmd.ItemMin)
			case cmd.ItemCount == nil && cmd.ItemMin == nil && got < 1:
				return fmt.Errorf("%w: %s missing item %q", errExpect, c.Name, cmd.HasItem)
			}
		}
		if cmd.HasBadge != "" && !slices.Contains(ps.Badges, cmd.HasBadge) {
			return fmt.Errorf("%w: %s missing badge %q", errExpect, c.Name, cmd.HasBadge)
		}
		return nil
	})
}

func (p *player) assertTile(ctx context.Context, raw []byte, _ *playResult) error {
	cmd, err := decode[playAssertTile](raw)
	if err != nil {
		return err
	}
	if cmd.X == nil || cmd.Y == nil {
		return fmt.Errorf("%w: assert_tile requires x and y", errPlay)
	}
	z := 0
	if cmd.Z != nil {
		z = *cmd.Z
	}
	return p.st.View(ctx, func(tx *store.Tx) error {
		t, err := tileOrDefault(tx, *cmd.X, *cmd.Y, z)
		if err != nil {
			return err
		}
		if cmd.Terrain != "" && t.Terrain != cmd.Terrain {
			return fmt.Errorf("%w: tile (%d,%d,%d) terrain = %q, want %q", errExpect, t.X, t.Y, t.Z, t.Terrain, cmd.Terrain)
		}
		if cmd.Region != "" && t.Region != cmd.Region {
			return fmt.Errorf("%w: tile (%d,%d,%d) region = %q, want %q", errExpect, t.X, t.Y, t.Z, t.Region, cmd.Region)
		}
		if cmd.Building != "" {
			want := cmd.Building
			if want == "none" {
				want = ""
			}
			if t.Building != want {
				return fmt.Errorf("%w: tile (%d,%d,%d) building = %q, want %q", errExpect, t.X, t.Y, t.Z, t.Building, want)
			}
		}
		if cmd.HPMin != nil && t.HP < *cmd.HPMin {
			return fmt.Errorf("%w: tile (%d,%d,%d) hp = %d, want >= %d", errExpect, t.X, t.Y, t.Z, t.HP, *cmd.HPMin)
		}
		if cmd.HPMax != nil && t.HP > *cmd.HPMax {
			return fmt.Errorf("%w: tile (%d,%d,%d) hp = %d, want <= %d", errExpect, t.X, t.Y, t.Z, t.HP, *cmd.HPMax)
		}
		if cmd.Writing != nil && t.Writing != *cmd.Writing {
			return fmt.Errorf("%w: tile (%d,%d,%d) writing = %q, want %q", errExpect, t.X, t.Y, t.Z, t.Writing, *cmd.Writing)
		}
		if cmd.Settlement != "" {
			s, err := lookupSettlement(tx, cmd.Settlement)
			if err != nil {
				return err
			}
			if t.SettlementID != s.ID {
				return fmt.Errorf("%w: tile (%d,%d,%d) settlement_id = %d, want %d", errExpect, t.X, t.Y, t.Z, t.SettlementID, s.ID)
			}
		}
		if cmd.HasItem != "" {
			items, err := tx.TileItems(t.X, t.Y, t.Z)
			if err != nil {
				return err
			}
			got := 0
			for _, it := range items {
				if it.ItemID == cmd.HasItem {
					got = it.Count
					break
				}
			}
			switch {
			case cmd.ItemCount != nil && got != *cmd.ItemCount:
				return fmt.Errorf("%w: tile (%d,%d,%d) item %q count = %d, want %d", errExpect, t.X, t.Y, t.Z, cmd.HasItem, got, *cmd.ItemCount)
			case cmd.ItemMin != nil && got < *cmd.ItemMin:
				return fmt.Errorf("%w: tile (%d,%d,%d) item %q count = %d, want >= %d", errExpect, t.X, t.Y, t.Z, cmd.HasItem, got, *cmd.ItemMin)
			case cmd.ItemCount == nil && cmd.ItemMin == nil && got < 1:
				return fmt.Errorf("%w: tile (%d,%d,%d) missing item %q", errExpect, t.X, t.Y, t.Z, cmd.HasItem)
			}
		}
		return nil
	})
}

func (p *player) assertSettlement(ctx context.Context, raw []byte, _ *playResult) error {
	cmd, err := decode[playAssertSettlement](raw)
	if err != nil {
		return err
	}
	return p.st.View(ctx, func(tx *store.Tx) error {
		s, err := lookupSettlement(tx, cmd.Settlement)
		if err != nil {
			return err
		}
		if cmd.Leader != "" {
			leader, err := game.LookupPlayer(tx, cmd.Leader)
			if err != nil {
				return err
			}
			if s.LeaderID != leader.ID {
				return fmt.Errorf("%w: settlement %q leader_id = %d, want %d (%s)", errExpect, s.Name, s.LeaderID, leader.ID, leader.Name)
			}
		}
		if cmd.Open != nil && s.Open != *cmd.Open {
			return fmt.Errorf("%w: settlement %q open = %t, want %t", errExpect, s.Name, s.Open, *cmd.Open)
		}
		if cmd.Destroyed != nil {
			isDestroyed := s.Destroyed != nil && !s.Destroyed.IsZero()
			if isDestroyed != *cmd.Destroyed {
				return fmt.Errorf("%w: settlement %q destroyed = %t, want %t", errExpect, s.Name, isDestroyed, *cmd.Destroyed)
			}
		}
		if cmd.FavorMin != nil && s.Favor < *cmd.FavorMin {
			return fmt.Errorf("%w: settlement %q favor = %d, want >= %d", errExpect, s.Name, s.Favor, *cmd.FavorMin)
		}
		if cmd.MembersMin != nil {
			members, err := tx.SettlementMembers(s.ID)
			if err != nil {
				return err
			}
			if len(members) < *cmd.MembersMin {
				return fmt.Errorf("%w: settlement %q members = %d, want >= %d", errExpect, s.Name, len(members), *cmd.MembersMin)
			}
		}
		return nil
	})
}

func (p *player) assertMessage(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playAssertMessage](raw)
	if err != nil {
		return err
	}
	return p.st.View(ctx, func(tx *store.Tx) error {
		c, err := game.LookupPlayer(tx, cmd.As)
		if err != nil {
			return fmt.Errorf("player %q: %w", cmd.As, err)
		}
		page, err := game.LoadChatPage(tx, c.ID, 1, 50)
		if err != nil {
			return err
		}
		skills, err := tx.CharacterSkills(c.ID)
		if err != nil {
			return err
		}
		hasTriage := slices.Contains(skills, "triage")

		for _, m := range page.Messages {
			if cmd.Type != "" && m.Raw.Type != cmd.Type {
				continue
			}
			if cmd.Contains != "" {
				rendered, _ := web.RenderMessageHTML(p.data, m, c.ID, hasTriage, res.Now)
				pt := plainText(rendered)
				if !strings.Contains(m.Raw.Text, cmd.Contains) &&
					!strings.Contains(m.Raw.PayloadJSON, cmd.Contains) &&
					!strings.Contains(pt, cmd.Contains) {
					continue
				}
			}
			return nil
		}
		return fmt.Errorf("%w: %s has no message matching type=%q contains=%q (checked %d)",
			errExpect, c.Name, cmd.Type, cmd.Contains, len(page.Messages))
	})
}

func (p *player) assertView(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playAssertView](raw)
	if err != nil {
		return err
	}
	return p.st.View(ctx, func(tx *store.Tx) error {
		c, err := game.LookupPlayer(tx, cmd.As)
		if err != nil {
			return fmt.Errorf("player %q: %w", cmd.As, err)
		}
		gv, err := game.LoadGameView(tx, p.data, res.Now, c.ID)
		if err != nil {
			return err
		}
		avail := game.AvailableActionKeys(gv.Actions)
		if cmd.HasAction != "" && !slices.Contains(avail, cmd.HasAction) {
			return fmt.Errorf("%w: %s view missing action %q (has %v)", errExpect, c.Name, cmd.HasAction, avail)
		}
		if cmd.LacksAction != "" && slices.Contains(avail, cmd.LacksAction) {
			return fmt.Errorf("%w: %s view unexpectedly has action %q", errExpect, c.Name, cmd.LacksAction)
		}
		return nil
	})
}

func (p *player) assertRanking(ctx context.Context, raw []byte, res *playResult) error {
	cmd, err := decode[playAssertRanking](raw)
	if err != nil {
		return err
	}
	return p.st.View(ctx, func(tx *store.Tx) error {
		rv, err := game.LoadRankings(tx, p.data, res.Now, cmd.Metric, cmd.DevView)
		if err != nil {
			return err
		}
		rows := len(rv.Players)
		isSettlement := rv.Spec.Type == "settlement"
		if isSettlement {
			rows = len(rv.Settlements)
		}
		if cmd.MinRows != nil && rows < *cmd.MinRows {
			return fmt.Errorf("%w: ranking %q rows = %d, want >= %d", errExpect, cmd.Metric, rows, *cmd.MinRows)
		}
		if cmd.Top != "" {
			if isSettlement {
				if len(rv.Settlements) == 0 {
					return fmt.Errorf("%w: ranking %q has no settlement rows", errExpect, cmd.Metric)
				}
				topName := rv.Settlements[0].SyntheticName
				if rv.Settlements[0].Settlement != nil {
					topName = rv.Settlements[0].Settlement.Name
				}
				if !strings.EqualFold(topName, cmd.Top) {
					return fmt.Errorf("%w: ranking %q top settlement = %q, want %q", errExpect, cmd.Metric, topName, cmd.Top)
				}
			} else {
				if len(rv.Players) == 0 {
					return fmt.Errorf("%w: ranking %q has no player rows", errExpect, cmd.Metric)
				}
				topName := rv.Players[0].Character.Name
				if !strings.EqualFold(topName, cmd.Top) {
					return fmt.Errorf("%w: ranking %q top player = %q, want %q", errExpect, cmd.Metric, topName, cmd.Top)
				}
			}
		}
		return nil
	})
}

// --- State snapshots & helpers ---

func (p *player) playerState(tx *store.Tx, charID int) (*playPlayer, error) {
	c, err := tx.CharacterByID(charID)
	if err != nil {
		return nil, err
	}
	items, err := tx.CharacterItems(c.ID)
	if err != nil {
		return nil, err
	}
	inv := make(map[string]int, len(items))
	for _, st := range items {
		if st.Count != 0 {
			inv[st.ItemID] = st.Count
		}
	}
	skills, err := tx.CharacterSkills(c.ID)
	if err != nil {
		return nil, err
	}
	if skills == nil {
		skills = []string{}
	}
	slices.Sort(skills)

	badgeGrants, err := tx.CharacterBadges(c.ID)
	if err != nil {
		return nil, err
	}
	var badges []string
	for _, b := range badgeGrants {
		badges = append(badges, b.BadgeID)
	}
	slices.Sort(badges)

	settlementName := ""
	if c.SettlementID != 0 {
		if s, err := tx.SettlementByID(c.SettlementID); err == nil {
			settlementName = s.Name
		}
	}

	return &playPlayer{
		ID:         c.ID,
		Name:       c.Name,
		Slug:       c.Slug,
		X:          c.X,
		Y:          c.Y,
		Z:          c.Z,
		HP:         c.HP,
		MaxHP:      c.HPMax,
		AP:         c.AP(),
		Hunger:     c.Hunger,
		Level:      c.Level,
		XP:         map[string]int{"crafter": c.XPCrafter, "warrior": c.XPWarrior, "herbalist": c.XPHerbalist, "wanderer": c.XPWanderer},
		Weight:     game.CalculateWeight(p.data, items),
		Kills:      c.Kills,
		Frags:      c.Frags,
		Deaths:     c.Deaths,
		Revives:    c.Revives,
		Settlement: settlementName,
		Inventory:  inv,
		Skills:     skills,
		Badges:     badges,
	}, nil
}

func (p *player) sceneState(tx *store.Tx, charID int, now time.Time) (*playScene, error) {
	gv, err := game.LoadGameView(tx, p.data, now, charID)
	if err != nil {
		return nil, err
	}
	regionName := ""
	if gv.Center.Tile != nil && gv.Center.Tile.Region != "" {
		if reg := p.data.Regions[gv.Center.Tile.Region]; reg != nil {
			regionName = reg.Name
		} else {
			regionName = gv.Center.Tile.Region
		}
	}
	sc := &playScene{
		Season:    string(gv.Time.Season),
		Date:      gv.Time.String(),
		Region:    regionName,
		Actions:   game.AvailableActionKeys(gv.Actions),
		Players:   []string{},
		Creatures: []playCreature{},
		Messages:  []string{},
	}
	if gv.Center.Tile != nil {
		sc.Terrain = gv.Center.Tile.Terrain
		sc.TileHP = gv.Center.Tile.HP
		sc.Searches = gv.Center.Tile.Searches
		sc.Writing = strings.TrimSpace(gv.Center.Tile.Writing)
		if gv.Center.Tile.Building != "" {
			sc.Building = gv.Center.Tile.Building
			sc.BuildingHP = gv.Center.Tile.HP
		}
	}
	if gv.Exterior != nil && gv.Exterior.Building != "" {
		sc.Building = gv.Exterior.Building
		sc.BuildingHP = gv.Exterior.HP
	}
	if gv.CenterSettlement != nil {
		sc.Settlement = gv.CenterSettlement.Name
	}
	if gv.Terrain != nil {
		watered := gv.Center.Tile != nil && gv.Center.Tile.Watered
		sc.Description = gv.Terrain.Describe(gv.Time.Season, watered)
	}
	for _, other := range gv.Center.People {
		sc.Players = append(sc.Players, other.Name)
	}
	for _, cr := range gv.Center.Creatures {
		sc.Creatures = append(sc.Creatures, playCreature{
			ID:   cr.Character.ID,
			Kind: cr.Character.CreatureType,
			Name: cr.Character.Name,
			HP:   cr.Character.HP,
		})
	}
	if len(gv.Center.Items) > 0 {
		sc.Items = make(map[string]int, len(gv.Center.Items))
		for _, it := range gv.Center.Items {
			sc.Items[it.ItemID] = it.Count
		}
	}

	hasTriage := gv.SkillSet["triage"]
	for _, gm := range gv.Messages {
		rendered, err := web.RenderMessageHTML(p.data, gm, gv.Character.ID, hasTriage, now)
		if err != nil {
			return nil, err
		}
		if pt := plainText(rendered); pt != "" {
			sc.Messages = append(sc.Messages, pt)
		}
	}
	return sc, nil
}

func tileOrDefault(tx *store.Tx, x, y, z int) (*store.Tile, error) {
	t, err := tx.TileAt(x, y, z)
	if errors.Is(err, store.ErrNotFound) {
		def := data.DefaultTerrain
		if z != 0 {
			def = "nothing"
		}
		return &store.Tile{X: x, Y: y, Z: z, Terrain: def}, nil
	}
	return t, err
}

func itemCountMap(tx *store.Tx, charID int) (map[string]int, error) {
	items, err := tx.CharacterItems(charID)
	if err != nil {
		return nil, err
	}
	m := make(map[string]int, len(items))
	for _, st := range items {
		m[st.ItemID] = st.Count
	}
	return m, nil
}

func lookupSettlement(tx *store.Tx, ident string) (*store.Settlement, error) {
	if s, err := tx.SettlementBySlug(game.Slugify(ident)); err == nil {
		return s, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	all, err := tx.AllSettlements()
	if err != nil {
		return nil, err
	}
	for _, s := range all {
		if strings.EqualFold(s.Name, ident) || strings.EqualFold(s.Slug, ident) {
			return s, nil
		}
	}
	return nil, fmt.Errorf("settlement %q: %w", ident, store.ErrNotFound)
}

func abs(n int) int { return max(n, -n) }

var (
	htmlTimeDiv = regexp.MustCompile(`(?is)<div\s+class="time">.*?</div>`)
	htmlBreak   = regexp.MustCompile(`(?i)</?(br|p|div|li|ul|ol|tr|td|th|table|h[1-6]|hr)\b[^>]*>`)
	htmlTag     = regexp.MustCompile(`<[^>]*>`)
	spaces      = regexp.MustCompile(`\s+`)
)

// plainText strips HTML tags (and relative-time footer divs), unescapes HTML
// entities, and collapses runs of whitespace into single spaces.
func plainText(htm string) string {
	text := htmlTimeDiv.ReplaceAllString(htm, "")
	text = htmlTag.ReplaceAllString(htmlBreak.ReplaceAllString(text, " "), "")
	text = html.UnescapeString(text)
	return strings.TrimSpace(spaces.ReplaceAllString(text, " "))
}
