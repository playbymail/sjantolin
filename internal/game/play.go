// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// PlayOptions configures a scripted playthrough run.
type PlayOptions struct {
	Seed    uint64    // initial deterministic PRNG seed (default 1)
	Now     time.Time // initial simulated UTC clock (default 2026-06-01T12:00:00Z)
	Verbose bool      // log every executed step to Output
	Output  io.Writer // optional writer for verbose step logs
}

// PlayResult summarizes a completed playthrough script run.
type PlayResult struct {
	StepsExecuted int
	Assertions    int
	FinalTime     time.Time
}

// PlayTile is an inline tile specification for bootstrap steps in play scripts.
type PlayTile struct {
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Terrain string `json:"terrain"`
	Region  string `json:"region,omitempty"`
}

// PlayStep represents a single JSONL instruction executed by RunPlayScript.
type PlayStep struct {
	Op          string `json:"op"`
	Comment     string `json:"comment,omitempty"`
	ExpectError string `json:"expect_error,omitempty"`

	// Time & RNG
	Now      string  `json:"now,omitempty"`
	Duration string  `json:"duration,omitempty"`
	Seed     *uint64 `json:"seed,omitempty"`

	// World & tiles
	Map      string     `json:"map,omitempty"`
	Tiles    []PlayTile `json:"tiles,omitempty"`
	Admin    string     `json:"admin,omitempty"`
	X        *int       `json:"x,omitempty"`
	Y        *int       `json:"y,omitempty"`
	Z        *int       `json:"z,omitempty"`
	Terrain  string     `json:"terrain,omitempty"`
	Region   string     `json:"region,omitempty"`
	Building string     `json:"building,omitempty"`

	// Characters, accounts, admin
	Player   string `json:"player,omitempty"`
	Email    string `json:"email,omitempty"`
	Password string `json:"password,omitempty"`
	Badge    string `json:"badge,omitempty"`
	Target   string `json:"target,omitempty"`
	As       string `json:"as,omitempty"`
	Creature string `json:"creature,omitempty"`

	// Gameplay actions, movement, chat, skills, settlements, profiles
	Dir        string `json:"dir,omitempty"`
	Action     string `json:"action,omitempty"`
	Item       string `json:"item,omitempty"`
	Recipe     string `json:"recipe,omitempty"`
	Quantity   int    `json:"quantity,omitempty"`
	Count      int    `json:"count,omitempty"`
	Message    string `json:"message,omitempty"`
	Text       string `json:"text,omitempty"`
	Name       string `json:"name,omitempty"`
	Skill      string `json:"skill,omitempty"`
	Category   string `json:"category,omitempty"`
	Amount     int    `json:"amount,omitempty"`
	Settlement string `json:"settlement,omitempty"`
	Group      string `json:"group,omitempty"`

	// Profile & settlement edits
	Bio              *string `json:"bio,omitempty"`
	ImageURL         *string `json:"image_url,omitempty"`
	Title            *string `json:"title,omitempty"`
	Motto            *string `json:"motto,omitempty"`
	Description      *string `json:"description,omitempty"`
	WebsiteURL       *string `json:"website_url,omitempty"`
	LeaderTitle      *string `json:"leader_title,omitempty"`
	MemberTitle      *string `json:"member_title,omitempty"`
	ProvisionalTitle *string `json:"provisional_title,omitempty"`
	Open             *bool   `json:"open,omitempty"`

	// Assertions
	HP          *int     `json:"hp,omitempty"`
	HPMin       *int     `json:"hp_min,omitempty"`
	HPMax       *int     `json:"hp_max,omitempty"`
	APMin       *float64 `json:"ap_min,omitempty"`
	APMax       *float64 `json:"ap_max,omitempty"`
	Level       *int     `json:"level,omitempty"`
	KillsMin    *int     `json:"kills_min,omitempty"`
	FragsMin    *int     `json:"frags_min,omitempty"`
	DeathsMin   *int     `json:"deaths_min,omitempty"`
	RevivesMin  *int     `json:"revives_min,omitempty"`
	HasSkill    string   `json:"has_skill,omitempty"`
	LacksSkill  string   `json:"lacks_skill,omitempty"`
	HasItem     string   `json:"has_item,omitempty"`
	ItemCount   *int     `json:"item_count,omitempty"`
	ItemMin     *int     `json:"item_min,omitempty"`
	HasBadge    string   `json:"has_badge,omitempty"`
	Banned      *bool    `json:"banned,omitempty"`
	Developer   *bool    `json:"developer,omitempty"`
	Writing     *string  `json:"writing,omitempty"`
	Leader      string   `json:"leader,omitempty"`
	Destroyed   *bool    `json:"destroyed,omitempty"`
	MembersMin  *int     `json:"members_min,omitempty"`
	FavorMin    *int     `json:"favor_min,omitempty"`
	MsgType     string   `json:"type,omitempty"`
	Contains    string   `json:"contains,omitempty"`
	HasAction   string   `json:"has_action,omitempty"`
	LacksAction string   `json:"lacks_action,omitempty"`
	Metric      string   `json:"metric,omitempty"`
	Top         string   `json:"top,omitempty"`
	MinRows     *int     `json:"min_rows,omitempty"`
	DevView     bool     `json:"dev_view,omitempty"`
}

type playRunner struct {
	ctx       context.Context
	st        *store.Store
	d         *data.Data
	now       time.Time
	rng       *Rand
	verbose   bool
	out       io.Writer
	creatures map[string]int // alias -> creature character ID
	lastSpawn int
	res       PlayResult
}

// RunPlayScript executes a newline-delimited JSON playthrough script against
// st and d using a deterministic clock and PRNG.
func RunPlayScript(ctx context.Context, st *store.Store, d *data.Data, r io.Reader, opts PlayOptions) (PlayResult, error) {
	seed := opts.Seed
	if seed == 0 {
		seed = 1
	}
	now := opts.Now.UTC()
	if now.IsZero() {
		now = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	}
	if err := st.InitSchema(ctx); err != nil {
		return PlayResult{}, err
	}

	runner := &playRunner{
		ctx:       ctx,
		st:        st,
		d:         d,
		now:       now,
		rng:       NewRand(seed),
		verbose:   opts.Verbose,
		out:       opts.Output,
		creatures: make(map[string]int),
	}

	sc := bufio.NewScanner(r)
	// Allow moderately large inline JSON lines (e.g. inline tile grids).
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	lineNo := 0
	for sc.Scan() {
		lineNo++
		raw := strings.TrimSpace(sc.Text())
		if raw == "" || strings.HasPrefix(raw, "#") || strings.HasPrefix(raw, "//") {
			continue
		}

		var step PlayStep
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&step); err != nil {
			return runner.res, fmt.Errorf("line %d: decode step: %w", lineNo, err)
		}
		if step.Op == "" || step.Op == "comment" {
			if runner.verbose && runner.out != nil && step.Comment != "" {
				fmt.Fprintf(runner.out, "[line %d] # %s\n", lineNo, step.Comment)
			}
			continue
		}

		err := runner.execStep(step)
		if step.ExpectError != "" {
			if err == nil {
				return runner.res, fmt.Errorf("line %d (%s): expected error containing %q, got nil", lineNo, step.Op, step.ExpectError)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(step.ExpectError)) {
				return runner.res, fmt.Errorf("line %d (%s): error %q does not contain %q", lineNo, step.Op, err.Error(), step.ExpectError)
			}
			runner.res.Assertions++
		} else if err != nil {
			return runner.res, fmt.Errorf("line %d (%s): %w", lineNo, step.Op, err)
		}

		runner.res.StepsExecuted++
		if runner.verbose && runner.out != nil {
			note := ""
			if step.Comment != "" {
				note = " — " + step.Comment
			}
			fmt.Fprintf(runner.out, "[line %d] ok %s%s\n", lineNo, step.Op, note)
		}
	}
	if err := sc.Err(); err != nil {
		return runner.res, fmt.Errorf("read script: %w", err)
	}

	runner.res.FinalTime = runner.now
	return runner.res, nil
}

func (p *playRunner) execStep(step PlayStep) error {
	switch step.Op {
	case "clock":
		t, err := time.Parse(time.RFC3339, step.Now)
		if err != nil {
			return fmt.Errorf("parse now %q: %w", step.Now, err)
		}
		p.now = t.UTC()
		return nil

	case "advance":
		dur, err := time.ParseDuration(step.Duration)
		if err != nil {
			return fmt.Errorf("parse duration %q: %w", step.Duration, err)
		}
		p.now = p.now.Add(dur).UTC()
		return nil

	case "seed":
		if step.Seed == nil {
			return errors.New("seed is required")
		}
		p.rng = NewRand(*step.Seed)
		return nil

	case "bootstrap":
		opts := BootstrapOptions{
			MapName:       step.Map,
			AdminName:     step.Admin,
			AdminEmail:    step.Email,
			AdminPassword: step.Password,
			Now:           p.now,
		}
		if step.X != nil {
			opts.AdminX = *step.X
		}
		if step.Y != nil {
			opts.AdminY = *step.Y
		}
		if len(step.Tiles) > 0 {
			opts.Tiles = make([]data.MapTile, len(step.Tiles))
			for i, t := range step.Tiles {
				opts.Tiles[i] = data.MapTile{
					X:       t.X,
					Y:       t.Y,
					Terrain: t.Terrain,
					Region:  t.Region,
				}
			}
		}
		_, err := Bootstrap(p.ctx, p.st, p.d, opts)
		return err

	case "paint":
		if step.X == nil || step.Y == nil {
			return errors.New("paint requires x and y")
		}
		z := 0
		if step.Z != nil {
			z = *step.Z
		}
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			return DevPaintTile(tx, p.d, *step.X, *step.Y, z, step.Terrain, step.Region)
		})

	case "register":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			var settlementID int
			if step.Settlement != "" {
				s, err := lookupSettlement(tx, step.Settlement)
				if err != nil {
					return err
				}
				settlementID = s.ID
			}
			pw := step.Password
			if pw == "" {
				pw = "password"
			}
			email := step.Email
			if email == "" {
				email = Slugify(step.Player) + "@example.com"
			}
			_, err := Register(tx, p.d, p.rng, p.now, RegisterRequest{
				Username:     step.Player,
				Email:        email,
				Password:     pw,
				Password2:    pw,
				SettlementID: settlementID,
				BcryptCost:   bcrypt.MinCost,
			})
			return err
		})

	case "login":
		return p.st.View(p.ctx, func(tx *store.Tx) error {
			_, err := Authorize(tx, step.Email, step.Password)
			return err
		})

	case "admin":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			switch step.Action {
			case "set-dev":
				_, err := AdminSetDeveloper(tx, step.Player, true)
				return err
			case "unset-dev":
				_, err := AdminSetDeveloper(tx, step.Player, false)
				return err
			case "ban":
				_, err := AdminSetBanned(tx, step.Player, true)
				return err
			case "unban":
				_, err := AdminSetBanned(tx, step.Player, false)
				return err
			case "grant-badge":
				_, err := AdminGrantBadge(tx, p.d, p.now, step.Player, step.Badge)
				return err
			case "change-password":
				_, err := AdminChangePassword(tx, step.Player, step.Password, bcrypt.MinCost)
				return err
			default:
				return fmt.Errorf("unknown admin action %q", step.Action)
			}
		})

	case "teleport":
		if step.X == nil || step.Y == nil {
			return errors.New("teleport requires x and y")
		}
		z := 0
		if step.Z != nil {
			z = *step.Z
		}
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			return DevTeleportToCoords(tx, p.d, p.now, c.ID, *step.X, *step.Y, z)
		})

	case "give_item":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			qty := step.Count
			if qty == 0 {
				qty = step.Quantity
			}
			if qty <= 0 {
				qty = 1
			}
			return DevMaterializeItem(tx, p.d, c.ID, step.Item, qty)
		})

	case "give_xp":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			return tx.GiveXP(c.ID, step.Category, step.Amount)
		})

	case "replenish_ap":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			return DevReplenishAP(tx, c.ID)
		})

	case "replenish_hp":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			return DevReplenishHP(tx, p.now, c.ID)
		})

	case "daze":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			return DevDaze(tx, p.now, c.ID)
		})

	case "spawn_creature":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			id, err := DevSpawnCreature(tx, p.d, p.now, c.ID, step.Creature)
			if err != nil {
				return err
			}
			p.lastSpawn = id
			if step.As != "" {
				p.creatures[step.As] = id
			}
			return nil
		})

	case "construct":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			return DevConstructBuilding(tx, p.d, c.ID, step.Building)
		})

	case "destroy_building":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			return DevDestroyBuilding(tx, p.d, p.now, p.rng, c.ID)
		})

	case "announce":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			return DevAnnounce(tx, p.now, p.rng, step.Text)
		})

	case "move":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			return Move(tx, p.d, p.now, c.ID, step.Dir)
		})

	case "action":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			targetID, err := p.resolveTarget(tx, c, step.Target)
			if err != nil {
				return err
			}
			qty := step.Quantity
			cnt := step.Count
			if qty == 0 {
				qty = cnt
			}
			if cnt == 0 {
				cnt = qty
			}
			params := ActionParams{
				Item:     step.Item,
				TargetID: targetID,
				Quantity: qty,
				Count:    cnt,
				Recipe:   step.Recipe,
				Building: step.Building,
				Message:  step.Message,
			}
			_, err = ExecuteAction(tx, p.d, p.now, p.rng, c.ID, step.Action, params)
			return err
		})

	case "chat":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			return ParseAndSendChat(tx, p.now, p.rng, c.ID, step.Text)
		})

	case "settle":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			_, err = FoundSettlement(tx, p.d, p.now, p.rng, c.ID, step.Name)
			return err
		})

	case "buy_skill":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			return BuySkill(tx, p.d, p.now, p.rng, c.ID, step.Skill)
		})

	case "sell_skill":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			return SellSkill(tx, p.d, p.now, p.rng, c.ID, step.Skill)
		})

	case "update_profile":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			return UpdateProfile(tx, p.d, c.ID, UpdateProfileRequest{
				Bio:      step.Bio,
				ImageURL: step.ImageURL,
				Title:    step.Title,
			})
		})

	case "update_settlement":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			s, err := lookupSettlement(tx, step.Settlement)
			if err != nil {
				return err
			}
			req := UpdateSettlementProfileRequest{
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
			if step.Name != "" {
				req.Name = step.Name
			}
			if step.Description != nil {
				req.Description = *step.Description
			}
			if step.ImageURL != nil {
				req.ImageURL = *step.ImageURL
			}
			if step.Motto != nil {
				req.Motto = *step.Motto
			}
			if step.LeaderTitle != nil {
				req.LeaderTitle = *step.LeaderTitle
			}
			if step.MemberTitle != nil {
				req.MemberTitle = *step.MemberTitle
			}
			if step.ProvisionalTitle != nil {
				req.ProvisionalTitle = *step.ProvisionalTitle
			}
			if step.WebsiteURL != nil {
				req.WebsiteURL = *step.WebsiteURL
			}
			if step.Open != nil {
				req.Open = *step.Open
			}
			return UpdateSettlementProfile(tx, s.ID, req)
		})

	case "vote":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			s, err := lookupSettlement(tx, step.Settlement)
			if err != nil {
				return err
			}
			voter, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			target, err := LookupPlayer(tx, step.Target)
			if err != nil {
				return err
			}
			return VoteForMember(tx, p.now, p.rng, s.ID, voter.ID, target.ID)
		})

	case "promote":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			s, err := lookupSettlement(tx, step.Settlement)
			if err != nil {
				return err
			}
			leader, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			target, err := LookupPlayer(tx, step.Target)
			if err != nil {
				return err
			}
			return PromoteMember(tx, p.now, p.rng, s.ID, leader.ID, target.ID)
		})

	case "evict":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			s, err := lookupSettlement(tx, step.Settlement)
			if err != nil {
				return err
			}
			leader, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			target, err := LookupPlayer(tx, step.Target)
			if err != nil {
				return err
			}
			return EvictMember(tx, p.now, p.rng, s.ID, leader.ID, target.ID)
		})

	case "leave_settlement":
		return p.st.Update(p.ctx, func(tx *store.Tx) error {
			s, err := lookupSettlement(tx, step.Settlement)
			if err != nil {
				return err
			}
			c, err := LookupPlayer(tx, step.Player)
			if err != nil {
				return err
			}
			return LeaveSettlement(tx, p.now, p.rng, s.ID, c.ID)
		})

	case "tick":
		_, err := RunTick(p.ctx, p.st, p.d, p.now, p.rng, step.Group)
		return err

	case "assert_player":
		p.res.Assertions++
		return p.assertPlayer(step)

	case "assert_tile":
		p.res.Assertions++
		return p.assertTile(step)

	case "assert_settlement":
		p.res.Assertions++
		return p.assertSettlement(step)

	case "assert_message":
		p.res.Assertions++
		return p.assertMessage(step)

	case "assert_view":
		p.res.Assertions++
		return p.assertView(step)

	case "assert_ranking":
		p.res.Assertions++
		return p.assertRanking(step)

	default:
		return fmt.Errorf("unknown op %q", step.Op)
	}
}

func (p *playRunner) resolveTarget(tx *store.Tx, actor *store.Character, target string) (int, error) {
	if target == "" {
		return 0, nil
	}
	if id, ok := p.creatures[target]; ok {
		return id, nil
	}
	if c, err := LookupPlayer(tx, target); err == nil {
		return c.ID, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return 0, err
	}
	// Fall back to matching a creature on actor's tile by creature_type or name.
	chars, err := tx.CharactersAt(actor.X, actor.Y, actor.Z)
	if err != nil {
		return 0, err
	}
	for _, ch := range chars {
		if ch.IsCreature && (strings.EqualFold(ch.CreatureType, target) || strings.EqualFold(ch.Name, target)) {
			return ch.ID, nil
		}
	}
	return 0, fmt.Errorf("target %q not found", target)
}

func lookupSettlement(tx *store.Tx, ident string) (*store.Settlement, error) {
	if s, err := tx.SettlementBySlug(Slugify(ident)); err == nil {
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

func (p *playRunner) assertPlayer(step PlayStep) error {
	return p.st.View(p.ctx, func(tx *store.Tx) error {
		c, err := LookupPlayer(tx, step.Player)
		if err != nil {
			return err
		}
		if step.X != nil && c.X != *step.X {
			return fmt.Errorf("%s x = %d, want %d", c.Name, c.X, *step.X)
		}
		if step.Y != nil && c.Y != *step.Y {
			return fmt.Errorf("%s y = %d, want %d", c.Name, c.Y, *step.Y)
		}
		if step.Z != nil && c.Z != *step.Z {
			return fmt.Errorf("%s z = %d, want %d", c.Name, c.Z, *step.Z)
		}
		if step.HP != nil && c.HP != *step.HP {
			return fmt.Errorf("%s hp = %d, want %d", c.Name, c.HP, *step.HP)
		}
		if step.HPMin != nil && c.HP < *step.HPMin {
			return fmt.Errorf("%s hp = %d, want >= %d", c.Name, c.HP, *step.HPMin)
		}
		if step.HPMax != nil && c.HP > *step.HPMax {
			return fmt.Errorf("%s hp = %d, want <= %d", c.Name, c.HP, *step.HPMax)
		}
		if step.APMin != nil && c.AP() < *step.APMin {
			return fmt.Errorf("%s ap = %.3f, want >= %.3f", c.Name, c.AP(), *step.APMin)
		}
		if step.APMax != nil && c.AP() > *step.APMax {
			return fmt.Errorf("%s ap = %.3f, want <= %.3f", c.Name, c.AP(), *step.APMax)
		}
		if step.Level != nil && c.Level != *step.Level {
			return fmt.Errorf("%s level = %d, want %d", c.Name, c.Level, *step.Level)
		}
		if step.KillsMin != nil && c.Kills < *step.KillsMin {
			return fmt.Errorf("%s kills = %d, want >= %d", c.Name, c.Kills, *step.KillsMin)
		}
		if step.FragsMin != nil && c.Frags < *step.FragsMin {
			return fmt.Errorf("%s frags = %d, want >= %d", c.Name, c.Frags, *step.FragsMin)
		}
		if step.DeathsMin != nil && c.Deaths < *step.DeathsMin {
			return fmt.Errorf("%s deaths = %d, want >= %d", c.Name, c.Deaths, *step.DeathsMin)
		}
		if step.RevivesMin != nil && c.Revives < *step.RevivesMin {
			return fmt.Errorf("%s revives = %d, want >= %d", c.Name, c.Revives, *step.RevivesMin)
		}
		if step.Banned != nil && c.Banned != *step.Banned {
			return fmt.Errorf("%s banned = %t, want %t", c.Name, c.Banned, *step.Banned)
		}
		if step.Developer != nil && c.Developer != *step.Developer {
			return fmt.Errorf("%s developer = %t, want %t", c.Name, c.Developer, *step.Developer)
		}
		if step.Settlement != "" {
			if step.Settlement == "none" {
				if c.SettlementID != 0 {
					return fmt.Errorf("%s settlement_id = %d, want none (0)", c.Name, c.SettlementID)
				}
			} else {
				s, err := lookupSettlement(tx, step.Settlement)
				if err != nil {
					return err
				}
				if c.SettlementID != s.ID {
					return fmt.Errorf("%s settlement_id = %d, want %d (%s)", c.Name, c.SettlementID, s.ID, s.Name)
				}
			}
		}
		if step.HasSkill != "" || step.LacksSkill != "" {
			skills, err := loadSkillSet(tx, c.ID)
			if err != nil {
				return err
			}
			if step.HasSkill != "" && !skills[step.HasSkill] {
				return fmt.Errorf("%s missing expected skill %q", c.Name, step.HasSkill)
			}
			if step.LacksSkill != "" && skills[step.LacksSkill] {
				return fmt.Errorf("%s unexpectedly has skill %q", c.Name, step.LacksSkill)
			}
		}
		if step.HasItem != "" {
			inv, _, err := loadItemMap(tx, c.ID)
			if err != nil {
				return err
			}
			got := inv[step.HasItem]
			if step.ItemCount != nil {
				if got != *step.ItemCount {
					return fmt.Errorf("%s item %q count = %d, want %d", c.Name, step.HasItem, got, *step.ItemCount)
				}
			} else if step.ItemMin != nil {
				if got < *step.ItemMin {
					return fmt.Errorf("%s item %q count = %d, want >= %d", c.Name, step.HasItem, got, *step.ItemMin)
				}
			} else if got < 1 {
				return fmt.Errorf("%s missing expected item %q", c.Name, step.HasItem)
			}
		}
		if step.HasBadge != "" {
			badges, err := tx.CharacterBadges(c.ID)
			if err != nil {
				return err
			}
			found := false
			for _, b := range badges {
				if b.BadgeID == step.HasBadge {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("%s missing expected badge %q", c.Name, step.HasBadge)
			}
		}
		return nil
	})
}

func (p *playRunner) assertTile(step PlayStep) error {
	if step.X == nil || step.Y == nil {
		return errors.New("assert_tile requires x and y")
	}
	z := 0
	if step.Z != nil {
		z = *step.Z
	}
	return p.st.View(p.ctx, func(tx *store.Tx) error {
		t, err := loadTileOrSynthetic(tx, *step.X, *step.Y, z)
		if err != nil {
			return err
		}
		if step.Terrain != "" && t.Terrain != step.Terrain {
			return fmt.Errorf("tile (%d,%d,%d) terrain = %q, want %q", t.X, t.Y, t.Z, t.Terrain, step.Terrain)
		}
		if step.Building != "" {
			want := step.Building
			if want == "none" {
				want = ""
			}
			if t.Building != want {
				return fmt.Errorf("tile (%d,%d,%d) building = %q, want %q", t.X, t.Y, t.Z, t.Building, want)
			}
		}
		if step.HPMin != nil && t.HP < *step.HPMin {
			return fmt.Errorf("tile (%d,%d,%d) hp = %d, want >= %d", t.X, t.Y, t.Z, t.HP, *step.HPMin)
		}
		if step.HPMax != nil && t.HP > *step.HPMax {
			return fmt.Errorf("tile (%d,%d,%d) hp = %d, want <= %d", t.X, t.Y, t.Z, t.HP, *step.HPMax)
		}
		if step.Writing != nil && t.Writing != *step.Writing {
			return fmt.Errorf("tile (%d,%d,%d) writing = %q, want %q", t.X, t.Y, t.Z, t.Writing, *step.Writing)
		}
		if step.Settlement != "" {
			s, err := lookupSettlement(tx, step.Settlement)
			if err != nil {
				return err
			}
			if t.SettlementID != s.ID {
				return fmt.Errorf("tile (%d,%d,%d) settlement_id = %d, want %d", t.X, t.Y, t.Z, t.SettlementID, s.ID)
			}
		}
		if step.HasItem != "" {
			items, err := tx.TileItems(t.X, t.Y, t.Z)
			if err != nil {
				return err
			}
			got := 0
			for _, it := range items {
				if it.ItemID == step.HasItem {
					got = it.Count
					break
				}
			}
			if step.ItemCount != nil {
				if got != *step.ItemCount {
					return fmt.Errorf("tile (%d,%d,%d) item %q count = %d, want %d", t.X, t.Y, t.Z, step.HasItem, got, *step.ItemCount)
				}
			} else if step.ItemMin != nil {
				if got < *step.ItemMin {
					return fmt.Errorf("tile (%d,%d,%d) item %q count = %d, want >= %d", t.X, t.Y, t.Z, step.HasItem, got, *step.ItemMin)
				}
			} else if got < 1 {
				return fmt.Errorf("tile (%d,%d,%d) missing expected item %q", t.X, t.Y, t.Z, step.HasItem)
			}
		}
		return nil
	})
}

func (p *playRunner) assertSettlement(step PlayStep) error {
	return p.st.View(p.ctx, func(tx *store.Tx) error {
		s, err := lookupSettlement(tx, step.Settlement)
		if err != nil {
			return err
		}
		if step.Leader != "" {
			leader, err := LookupPlayer(tx, step.Leader)
			if err != nil {
				return err
			}
			if s.LeaderID != leader.ID {
				return fmt.Errorf("settlement %q leader_id = %d, want %d (%s)", s.Name, s.LeaderID, leader.ID, leader.Name)
			}
		}
		if step.Open != nil && s.Open != *step.Open {
			return fmt.Errorf("settlement %q open = %t, want %t", s.Name, s.Open, *step.Open)
		}
		if step.Destroyed != nil {
			isDestroyed := s.Destroyed != nil && !s.Destroyed.IsZero()
			if isDestroyed != *step.Destroyed {
				return fmt.Errorf("settlement %q destroyed = %t, want %t", s.Name, isDestroyed, *step.Destroyed)
			}
		}
		if step.FavorMin != nil && s.Favor < *step.FavorMin {
			return fmt.Errorf("settlement %q favor = %d, want >= %d", s.Name, s.Favor, *step.FavorMin)
		}
		if step.MembersMin != nil {
			members, err := tx.SettlementMembers(s.ID)
			if err != nil {
				return err
			}
			if len(members) < *step.MembersMin {
				return fmt.Errorf("settlement %q members = %d, want >= %d", s.Name, len(members), *step.MembersMin)
			}
		}
		return nil
	})
}

func (p *playRunner) assertMessage(step PlayStep) error {
	return p.st.View(p.ctx, func(tx *store.Tx) error {
		c, err := LookupPlayer(tx, step.Player)
		if err != nil {
			return err
		}
		page, err := LoadChatPage(tx, c.ID, 1, 50)
		if err != nil {
			return err
		}
		for _, m := range page.Messages {
			if step.MsgType != "" && m.Raw.Type != step.MsgType {
				continue
			}
			if step.Contains != "" && !strings.Contains(m.Raw.Text, step.Contains) && !strings.Contains(m.Raw.PayloadJSON, step.Contains) {
				continue
			}
			return nil
		}
		return fmt.Errorf("%s has no message matching type=%q contains=%q (checked %d messages)", c.Name, step.MsgType, step.Contains, len(page.Messages))
	})
}

func (p *playRunner) assertView(step PlayStep) error {
	return p.st.View(p.ctx, func(tx *store.Tx) error {
		c, err := LookupPlayer(tx, step.Player)
		if err != nil {
			return err
		}
		gv, err := LoadGameView(tx, p.d, p.now, c.ID)
		if err != nil {
			return err
		}
		if step.HasAction != "" && !hasAvailableAction(gv.Actions, step.HasAction) {
			return fmt.Errorf("%s view missing expected action %q", c.Name, step.HasAction)
		}
		if step.LacksAction != "" && hasAvailableAction(gv.Actions, step.LacksAction) {
			return fmt.Errorf("%s view unexpectedly has action %q", c.Name, step.LacksAction)
		}
		return nil
	})
}

func (p *playRunner) assertRanking(step PlayStep) error {
	return p.st.View(p.ctx, func(tx *store.Tx) error {
		rv, err := LoadRankings(tx, p.d, p.now, step.Metric, step.DevView)
		if err != nil {
			return err
		}
		rows := len(rv.Players)
		isSettlement := rv.Spec.Type == "settlement"
		if isSettlement {
			rows = len(rv.Settlements)
		}
		if step.MinRows != nil && rows < *step.MinRows {
			return fmt.Errorf("ranking %q rows = %d, want >= %d", step.Metric, rows, *step.MinRows)
		}
		if step.Top != "" {
			if isSettlement {
				if len(rv.Settlements) == 0 {
					return fmt.Errorf("ranking %q has no settlement rows", step.Metric)
				}
				topName := rv.Settlements[0].SyntheticName
				if rv.Settlements[0].Settlement != nil {
					topName = rv.Settlements[0].Settlement.Name
				}
				if !strings.EqualFold(topName, step.Top) {
					return fmt.Errorf("ranking %q top settlement = %q, want %q", step.Metric, topName, step.Top)
				}
			} else {
				if len(rv.Players) == 0 {
					return fmt.Errorf("ranking %q has no player rows", step.Metric)
				}
				topName := rv.Players[0].Character.Name
				if !strings.EqualFold(topName, step.Top) {
					return fmt.Errorf("ranking %q top player = %q, want %q", step.Metric, topName, step.Top)
				}
			}
		}
		return nil
	})
}

func hasAvailableAction(a *AvailableActions, key string) bool {
	if a == nil {
		return false
	}
	switch key {
	case "chop":
		return a.Chop != nil
	case "quarry":
		return a.Quarry != nil
	case "fill":
		return a.Fill != nil
	case "dig":
		return a.Dig != nil
	case "field_sow":
		return a.FieldSow != nil
	case "field_water":
		return a.FieldWater != nil
	case "field_harvest":
		return a.FieldHarvest != nil
	case "search":
		return a.Search != nil
	case "build":
		return a.Build != nil
	case "repair":
		return a.Repair != nil
	case "attack_building":
		return a.AttackBuilding != nil
	case "give_building":
		return a.GiveBuilding != nil
	case "take_building":
		return a.TakeBuilding != nil
	case "kick_out":
		return a.KickOut != nil
	case "settlement_kick":
		return a.SettlementKick != nil
	case "settlement_join":
		return a.SettlementJoin != nil
	case "write":
		return a.Write != nil
	case "sacrifice":
		return a.Sacrifice != nil
	case "attack_player":
		return a.AttackPlayer != nil
	case "use_player":
		return a.UsePlayer != nil
	case "give_player":
		return a.GivePlayer != nil
	case "use_self":
		return a.UseSelf != nil
	case "craft":
		return a.Craft != nil
	case "drop":
		return a.Drop != nil
	case "revive_self":
		return a.ReviveSelf != nil
	default:
		return false
	}
}
