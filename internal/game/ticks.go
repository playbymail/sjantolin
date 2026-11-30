// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/playbymail/sjantolin/internal/cerrs"
	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// Tick group identifiers matching clock.js and bin/tick_*.
const (
	TickAP     = "ap"
	TickHourly = "hourly"
	TickDay    = "day"
)

// AllTickGroups lists the scheduled tick groups in execution order.
var AllTickGroups = []string{TickAP, TickHourly, TickDay}

// ErrUnknownTickGroup is returned when an unrecognized tick group is requested.
const ErrUnknownTickGroup = cerrs.Error("unknown tick group")

const (
	apTickMinutes        = 10.0
	maxAPMilli           = int(data.MaxAP * 1000)
	drownDamage          = 5
	provisionalPeriod    = 24 * time.Hour
	fieldBaseGrowth      = 3
	fieldWateredGrowth   = fieldBaseGrowth * 3
	overuseDecayTenths   = 5 // 0.5 overuse per day
	creaturesPerNTiles   = 100.0
	foodRotChance        = 0.04
	stormRegionChance    = 0.1
	itemDecayChance      = 0.2
	hungerActiveWindow   = 24 * time.Hour
	hungerHPLoss         = 5
	hungerMaxHPLoss      = 4
	hungerMinMaxHP       = 10
)

// TickReport summarizes the work performed by one tick group execution.
type TickReport struct {
	Group                   string
	Boundary                time.Time
	APRecovered             int
	CreaturesMoved          int
	MembersPromoted         int
	CampfiresDiminished     int
	CampfiresDestroyed      int
	PlayersDrowned          int
	ElectionsChanged        int
	FieldsGrown             int
	CreaturesSpawned        int
	TilesGrown              int
	FoodRotted              int
	StormBuildingsHit       int
	StormBuildingsDestroyed int
	ItemsDecayed            int
	PlayersAutoAte          int
	PlayersHungered         int
}

// RunTick executes one tick group (ap, hourly, or day) inside a single
// Store.Update transaction.
func RunTick(ctx context.Context, st *store.Store, d *data.Data, now time.Time, rng *Rand, group string) (TickReport, error) {
	if !isValidTickGroup(group) {
		return TickReport{}, fmt.Errorf("%q: %w", group, ErrUnknownTickGroup)
	}
	if rng == nil {
		rng = NewRandomRand()
	}
	now = now.UTC()

	var report TickReport
	err := st.Update(ctx, func(tx *store.Tx) error {
		var err error
		report, err = RunTickTx(tx, d, now, rng, group)
		return err
	})
	return report, err
}

// RunTickTx executes one tick group inside an existing write transaction.
func RunTickTx(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, group string) (TickReport, error) {
	if rng == nil {
		rng = NewRandomRand()
	}
	now = now.UTC()

	switch group {
	case TickAP:
		return runTickAP(tx, d, now, rng)
	case TickHourly:
		return runTickHourly(tx, d, now, rng)
	case TickDay:
		return runTickDay(tx, d, now, rng)
	default:
		return TickReport{}, fmt.Errorf("%q: %w", group, ErrUnknownTickGroup)
	}
}

func isValidTickGroup(group string) bool {
	return group == TickAP || group == TickHourly || group == TickDay
}

// runTickAP runs the 10-minute AP and creature tick tasks in order.
//
// Coffee: bin/tick_ap/_tick
func runTickAP(tx *store.Tx, d *data.Data, now time.Time, rng *Rand) (TickReport, error) {
	rep := TickReport{Group: TickAP}
	var err error
	if rep.APRecovered, err = TickRecoverAP(tx, d, now); err != nil {
		return rep, fmt.Errorf("recover_ap: %w", err)
	}
	if rep.CreaturesMoved, err = TickMoveCreatures(tx, d, now, rng); err != nil {
		return rep, fmt.Errorf("move_creatures: %w", err)
	}
	return rep, nil
}

// runTickHourly runs the hourly settlement, campfire, and drowning tasks in order.
//
// Coffee: bin/tick_hourly/_tick
func runTickHourly(tx *store.Tx, d *data.Data, now time.Time, rng *Rand) (TickReport, error) {
	rep := TickReport{Group: TickHourly}
	var err error
	if rep.MembersPromoted, err = TickCheckSettlementMembership(tx, now, rng); err != nil {
		return rep, fmt.Errorf("check_settlement_membership: %w", err)
	}
	if rep.CampfiresDiminished, rep.CampfiresDestroyed, err = TickDiminishCampfires(tx, d, now, rng); err != nil {
		return rep, fmt.Errorf("diminish_campfires: %w", err)
	}
	if rep.PlayersDrowned, err = TickDrown(tx, d, now, rng); err != nil {
		return rep, fmt.Errorf("drown: %w", err)
	}
	return rep, nil
}

// runTickDay runs all 9 daily tasks in the exact order of bin/tick_day/_tick.
//
// Coffee: bin/tick_day/_tick
func runTickDay(tx *store.Tx, d *data.Data, now time.Time, rng *Rand) (TickReport, error) {
	rep := TickReport{Group: TickDay}
	var err error
	if rep.ElectionsChanged, err = TickHoldElections(tx, now, rng); err != nil {
		return rep, fmt.Errorf("hold_elections: %w", err)
	}
	if rep.FieldsGrown, err = TickGrowFields(tx, d); err != nil {
		return rep, fmt.Errorf("grow_fields: %w", err)
	}
	if err = TickRestoreSearchOdds(tx); err != nil {
		return rep, fmt.Errorf("restore_search_odds: %w", err)
	}
	if rep.CreaturesSpawned, err = TickSpawnCreatures(tx, d, now, rng); err != nil {
		return rep, fmt.Errorf("spawn_creatures: %w", err)
	}
	if rep.TilesGrown, err = TickGrowTiles(tx, d, now, rng); err != nil {
		return rep, fmt.Errorf("grow_tiles: %w", err)
	}
	if rep.FoodRotted, err = TickRotFood(tx, d, rng); err != nil {
		return rep, fmt.Errorf("rot_food: %w", err)
	}
	if rep.StormBuildingsHit, rep.StormBuildingsDestroyed, err = TickStorms(tx, d, now, rng); err != nil {
		return rep, fmt.Errorf("storms: %w", err)
	}
	if rep.ItemsDecayed, err = TickDecayDroppedItems(tx, d, rng); err != nil {
		return rep, fmt.Errorf("decay_dropped_items: %w", err)
	}
	if rep.PlayersAutoAte, rep.PlayersHungered, err = TickHunger(tx, d, now, rng); err != nil {
		return rep, fmt.Errorf("hunger: %w", err)
	}
	return rep, nil
}

// --- AP tick tasks ---

// TickRecoverAP grants each player below 100 AP one 10-minute slice of their
// hourly AP recovery rate, capped at 100 AP.
//
// Coffee: bin/tick_ap/recover_ap
func TickRecoverAP(tx *store.Tx, d *data.Data, now time.Time) (int, error) {
	players, err := tx.PlayersBelowAP(maxAPMilli)
	if err != nil {
		return 0, err
	}
	cutoff := ActivePlayerCutoff(now)
	type coordKey struct{ x, y, z int }
	tileCache := make(map[coordKey]*store.Tile)
	occCache := make(map[coordKey]int)

	updated := 0
	for _, c := range players {
		key := coordKey{c.X, c.Y, c.Z}
		tile, ok := tileCache[key]
		if !ok {
			t, err := tx.TileAt(c.X, c.Y, c.Z)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return updated, err
			}
			tile = t
			tileCache[key] = tile
		}
		occupants, ok := occCache[key]
		if !ok {
			chars, err := tx.CharactersAt(c.X, c.Y, c.Z)
			if err != nil {
				return updated, err
			}
			for _, other := range chars {
				if IsVisiblePlayer(other, cutoff) {
					occupants++
				}
			}
			occCache[key] = occupants
		}
		skills, err := loadSkillSet(tx, c.ID)
		if err != nil {
			return updated, err
		}
		recPerHour := CalculateRecovery(d, c, skills, tile, occupants)
		gainAP := (recPerHour / 60.0) * apTickMinutes
		deltaMilli := int(math.Round(gainAP * 1000.0))
		if c.APMilli+deltaMilli > maxAPMilli {
			deltaMilli = maxAPMilli - c.APMilli
		}
		if deltaMilli <= 0 {
			continue
		}
		minMilli := min(0, c.APMilli)
		if err := tx.ChangeAP(c.ID, deltaMilli, minMilli, maxAPMilli, nil); err != nil {
			return updated, err
		}
		updated++
	}
	return updated, nil
}

// TickMoveCreatures moves every mobile wildlife creature one step.
//
// Coffee: bin/tick_ap/move_creatures
func TickMoveCreatures(tx *store.Tx, d *data.Data, now time.Time, rng *Rand) (int, error) {
	creatures, err := tx.AllCreatures()
	if err != nil {
		return 0, err
	}
	moved := 0
	for _, c := range creatures {
		oldX, oldY, oldZ := c.X, c.Y, c.Z
		if err := MoveCreature(tx, d, now, rng, c); err != nil {
			return moved, err
		}
		if c.X != oldX || c.Y != oldY || c.Z != oldZ {
			moved++
		}
	}
	return moved, nil
}

// --- Hourly tick tasks ---

// TickCheckSettlementMembership promotes provisional settlement members who
// joined at least 24 hours ago to full resident status and notifies their settlement.
//
// Coffee: bin/tick_hourly/check_settlement_membership
func TickCheckSettlementMembership(tx *store.Tx, now time.Time, rng *Rand) (int, error) {
	cutoff := now.UTC().Add(-provisionalPeriod)
	members, err := tx.ProvisionalMembersJoinedBy(cutoff)
	if err != nil {
		return 0, err
	}
	promoted := 0
	for _, c := range members {
		if err := tx.PromoteMember(c.SettlementID, c.ID); err != nil {
			return promoted, err
		}
		if err := SendMessageSettlement(tx, rng, now, "nonprovisional", c, c.SettlementID, nil, "", "", MessagePayload{}); err != nil {
			return promoted, err
		}
		promoted++
	}
	return promoted, nil
}

// TickDiminishCampfires reduces each campfire's intensity by 1 HP, warning
// nearby players when low (HP <= 5) and extinguishing campfires at HP <= 1.
//
// Coffee: bin/tick_hourly/diminish_campfires
func TickDiminishCampfires(tx *store.Tx, d *data.Data, now time.Time, rng *Rand) (diminished, destroyed int, err error) {
	tiles, err := tx.TilesWithBuilding("campfire")
	if err != nil {
		return 0, 0, err
	}
	campfireMaxHP := 30
	if b := d.Buildings["campfire"]; b != nil {
		campfireMaxHP = b.MaxHP()
	}

	for _, tile := range tiles {
		if tile.HP <= 1 {
			if err := tx.ClearTileBuilding(tile.X, tile.Y, tile.Z); err != nil {
				return diminished, destroyed, err
			}
			tile.Building = ""
			tile.HP = 0
			tile.HQ = false
			tile.Writing = ""
			if err := recalculateTileRecoveries(tx, d, now, tile); err != nil {
				return diminished, destroyed, err
			}
			if err := SendMessageCoords(tx, rng, now, "campfire_destroyed", nil, tile.X, tile.Y, tile.Z, nil, "", "", MessagePayload{}); err != nil {
				return diminished, destroyed, err
			}
			destroyed++
			continue
		}

		oldHP := tile.HP
		if err := tx.UpdateTileHP(tile.X, tile.Y, tile.Z, -1, max(oldHP, campfireMaxHP)); err != nil {
			return diminished, destroyed, err
		}
		if oldHP <= 5 {
			if err := SendMessageCoords(tx, rng, now, "campfire_low", nil, tile.X, tile.Y, tile.Z, nil, "", "", MessagePayload{}); err != nil {
				return diminished, destroyed, err
			}
		}
		diminished++
	}
	return diminished, destroyed, nil
}

// TickDrown deals 5 HP damage to living players standing in deep water, or in
// shallow water without the swimming skill.
//
// Coffee: bin/tick_hourly/drown
func TickDrown(tx *store.Tx, d *data.Data, now time.Time, rng *Rand) (int, error) {
	players, err := tx.LivingPlayers()
	if err != nil {
		return 0, err
	}
	drowned := 0
	for _, c := range players {
		tile, err := tx.TileAt(c.X, c.Y, c.Z)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return drowned, err
		}
		terrainID := data.DefaultTerrain
		if tile != nil && tile.Terrain != "" {
			terrainID = tile.Terrain
		}
		terrain := d.Terrains[terrainID]
		if terrain == nil {
			terrain = d.Terrains[data.DefaultTerrain]
		}
		skills, err := loadSkillSet(tx, c.ID)
		if err != nil {
			return drowned, err
		}
		isDrowning := terrain.HasTag("deep") || (!skills["swimming"] && terrain.HasTag("shallow"))
		if !isDrowning {
			continue
		}

		newHP := max(0, c.HP-drownDamage)
		if err := tx.UpdateCharacterHP(c.ID, c.HP, newHP, now); err != nil {
			return drowned, err
		}
		if newHP == 0 && tile != nil {
			if err := recalculateTileRecoveries(tx, d, now, tile); err != nil {
				return drowned, err
			}
		}
		if err := SendMessage(tx, rng, now, "drowning", c, c.ID, "", "", MessagePayload{
			Damage: drownDamage,
			Kill:   newHP == 0,
		}); err != nil {
			return drowned, err
		}
		drowned++
	}
	return drowned, nil
}

// --- Daily tick tasks ---

// TickHoldElections tallies votes from active non-provisional settlement members
// and updates leadership when a challenger (or replacement for a vacant seat) wins.
//
// Coffee: bin/tick_day/hold_elections
func TickHoldElections(tx *store.Tx, now time.Time, rng *Rand) (int, error) {
	settlements, err := tx.AllSettlements()
	if err != nil {
		return 0, err
	}
	yesterday := now.UTC().Add(-provisionalPeriod)
	activeCutoff := ActivePlayerCutoff(now)

	type candidate struct {
		member store.SettlementMember
		votes  int
	}

	changed := 0
	for _, s := range settlements {
		if s.Destroyed != nil {
			continue
		}
		members, err := tx.SettlementMembers(s.ID)
		if err != nil {
			return changed, err
		}
		if len(members) == 0 {
			continue
		}

		activeChars, err := tx.ActiveSettlementMembers(s.ID, activeCutoff)
		if err != nil {
			return changed, err
		}
		activeIDs := make(map[int]bool, len(activeChars))
		for _, ac := range activeChars {
			activeIDs[ac.ID] = true
		}

		// Keep active members plus the current leader (matching filter_inactive_members).
		activeMembers := make([]store.SettlementMember, 0, len(members))
		for _, m := range members {
			if (s.LeaderID != 0 && m.CharacterID == s.LeaderID) || activeIDs[m.CharacterID] {
				activeMembers = append(activeMembers, m)
			}
		}
		if len(activeMembers) == 0 {
			continue
		}

		isProvisional := func(m store.SettlementMember) bool {
			if s.LeaderID != 0 && m.CharacterID == s.LeaderID {
				return false
			}
			return m.Provisional && m.Joined.After(yesterday)
		}

		countVotes := func(target store.SettlementMember) int {
			if isProvisional(target) {
				return 0
			}
			total := 0
			for _, voter := range activeMembers {
				if voter.VotingForID == target.CharacterID && !isProvisional(voter) {
					total++
				}
			}
			return total
		}

		var candidates []candidate
		for _, m := range activeMembers {
			isFounder := s.FounderID != 0 && s.FounderID == m.CharacterID
			isLeader := s.LeaderID != 0 && s.LeaderID == m.CharacterID
			votes := countVotes(m)
			if votes > 0 || isFounder || isLeader {
				candidates = append(candidates, candidate{member: m, votes: votes})
			}
		}
		if len(candidates) == 0 {
			continue
		}

		slices.SortFunc(candidates, func(a, b candidate) int {
			if c := cmp.Compare(b.votes, a.votes); c != 0 {
				return c
			}
			if a.member.Joined.Before(b.member.Joined) {
				return -1
			}
			if a.member.Joined.After(b.member.Joined) {
				return 1
			}
			return cmp.Compare(a.member.CharacterID, b.member.CharacterID)
		})

		winner := candidates[0].member
		if winner.CharacterID == s.LeaderID {
			continue
		}

		var loserName, loserSlug string
		if s.LeaderID != 0 {
			oldLeader, err := tx.CharacterByID(s.LeaderID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return changed, err
			}
			if oldLeader != nil {
				loserName = oldLeader.Name
				loserSlug = oldLeader.Slug
			}
		}
		winnerChar, err := tx.CharacterByID(winner.CharacterID)
		if err != nil {
			return changed, err
		}
		if err := tx.SetSettlementLeader(s.ID, winner.CharacterID); err != nil {
			return changed, err
		}

		leaderTitle := s.LeaderTitle
		if leaderTitle == "" {
			leaderTitle = "Leader"
		}
		if err := SendMessageSettlement(tx, rng, now, "election", winnerChar, s.ID, nil, "", "", MessagePayload{
			LoserName:   loserName,
			LoserSlug:   loserSlug,
			WinnerName:  winner.Name,
			WinnerSlug:  winner.Slug,
			LeaderTitle: leaderTitle,
		}); err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
}

// TickGrowFields advances sown fields (+3 HP, or +9 HP if watered, capped at
// field.hp_max), reduces tile overuse by 0.5, and clears watered flags.
//
// Coffee: bin/tick_day/grow_fields
func TickGrowFields(tx *store.Tx, d *data.Data) (int, error) {
	field := d.Buildings["field"]
	if field == nil {
		return 0, nil
	}
	minHP := field.HP
	maxHP := field.MaxHP()

	tiles, err := tx.GrowingFields(minHP, maxHP)
	if err != nil {
		return 0, err
	}
	grown := 0
	for _, tile := range tiles {
		growth := fieldBaseGrowth
		if tile.Watered {
			growth = fieldWateredGrowth
		}
		if err := tx.UpdateTileHP(tile.X, tile.Y, tile.Z, growth, maxHP); err != nil {
			return grown, err
		}
		grown++
	}
	if err := tx.DecayTileOveruse(overuseDecayTenths); err != nil {
		return grown, err
	}
	if err := tx.ClearAllTilesWatered(); err != nil {
		return grown, err
	}
	return grown, nil
}

// TickRestoreSearchOdds resets the daily search count to 0 on all tiles.
//
// Coffee: bin/tick_day/restore_search_odds
func TickRestoreSearchOdds(tx *store.Tx) error {
	return tx.ResetAllTileSearches()
}

// TickSpawnCreatures populates each region up to its per-100-tile wildlife cap
// on unbuilt habitable exterior tiles.
//
// Coffee: bin/tick_day/spawn_creatures
func TickSpawnCreatures(tx *store.Tx, d *data.Data, now time.Time, rng *Rand) (int, error) {
	allCreatures, err := tx.AllCreatures()
	if err != nil {
		return 0, err
	}
	type xy struct{ x, y int }
	creaturesByXY := make(map[xy][]string)
	for _, c := range allCreatures {
		if c.Z == 0 {
			k := xy{c.X, c.Y}
			creaturesByXY[k] = append(creaturesByXY[k], c.CreatureType)
		}
	}

	spawned := 0
	for _, regionID := range d.RegionIDs {
		region := d.Regions[regionID]
		if region == nil || len(region.Spawn) == 0 {
			continue
		}
		tiles, err := tx.TilesByRegionZ(region.ID, 0)
		if err != nil {
			return spawned, err
		}
		if len(tiles) == 0 {
			continue
		}

		currentCounts := make(map[string]int)
		for _, t := range tiles {
			for _, ct := range creaturesByXY[xy{t.X, t.Y}] {
				currentCounts[ct]++
			}
		}

		creatureIDs := make([]string, 0, len(region.Spawn))
		for cid := range region.Spawn {
			creatureIDs = append(creatureIDs, cid)
		}
		slices.Sort(creatureIDs)

		for _, cid := range creatureIDs {
			weight := region.Spawn[cid]
			creature := d.Creatures[cid]
			if creature == nil || weight <= 0 {
				continue
			}
			capCount := int(math.Ceil(weight * (float64(len(tiles)) / creaturesPerNTiles)))
			current := currentCounts[cid]
			if current >= capCount {
				continue
			}

			var habitable []*store.Tile
			for _, t := range tiles {
				if t.Building != "" {
					continue
				}
				tr := d.Terrains[t.Terrain]
				if len(creature.HabitatTags) == 0 || (tr != nil && creature.IsHabitable(tr.Tags)) {
					habitable = append(habitable, t)
				}
			}
			if len(habitable) == 0 {
				continue
			}

			toSpawn := capCount - current
			for range toSpawn {
				tile := habitable[rng.IntN(len(habitable))]
				if _, err := tx.CreateCreature(store.NewCreature{
					CreatureType: creature.ID,
					Name:         creature.Name,
					X:            tile.X,
					Y:            tile.Y,
					Z:            0,
					HP:           creature.HP,
					Now:          now,
				}); err != nil {
					return spawned, err
				}
				spawned++
			}
		}
	}
	return spawned, nil
}

// TickGrowTiles probabilistically advances exterior terrains (dirt -> grass ->
// woodland -> forest -> dense forest) according to seasonal growth odds.
//
// Coffee: bin/tick_day/grow_tiles
func TickGrowTiles(tx *store.Tx, d *data.Data, now time.Time, rng *Rand) (int, error) {
	season := Calendar(now).Season
	tiles, err := tx.AllTilesByZ(0)
	if err != nil {
		return 0, err
	}
	grown := 0
	for _, tile := range tiles {
		terrain := d.Terrains[tile.Terrain]
		if terrain == nil || terrain.GrowTarget == "" || terrain.GrowTarget == tile.Terrain {
			continue
		}
		if tile.Building != "" {
			if b := d.Buildings[tile.Building]; b != nil && (b.Exterior != "" || b.IsField) {
				continue
			}
		}
		odds := terrain.GrowOdds[season]
		if odds <= 0 {
			continue
		}
		if rng.Float64() < odds {
			if err := tx.SetTileTerrain(tile.X, tile.Y, tile.Z, terrain.GrowTarget); err != nil {
				return grown, err
			}
			grown++
		}
	}
	return grown, nil
}

// TickRotFood replaces each food item carried by a player or stored on a tile
// with rotten_food with a 4% independent chance per unit.
//
// Coffee: bin/tick_day/rot_food
func TickRotFood(tx *store.Tx, d *data.Data, rng *Rand) (int, error) {
	rotted := 0

	players, err := tx.AllPlayers()
	if err != nil {
		return 0, err
	}
	for _, c := range players {
		items, err := tx.CharacterItems(c.ID)
		if err != nil {
			return rotted, err
		}
		for _, stack := range items {
			it := d.Items[stack.ItemID]
			if it == nil || !it.HasTag("food") {
				continue
			}
			amount := binomialRoll(rng, stack.Count, foodRotChance)
			if amount <= 0 {
				continue
			}
			if err := tx.RemoveCharacterItem(c.ID, it.ID, amount); err != nil {
				return rotted, err
			}
			if err := tx.AddCharacterItem(c.ID, "rotten_food", amount); err != nil {
				return rotted, err
			}
			rotted += amount
		}
	}

	tiles, err := tx.TilesWithItems()
	if err != nil {
		return rotted, err
	}
	for _, tile := range tiles {
		items, err := tx.TileItems(tile.X, tile.Y, tile.Z)
		if err != nil {
			return rotted, err
		}
		for _, stack := range items {
			it := d.Items[stack.ItemID]
			if it == nil || !it.HasTag("food") {
				continue
			}
			amount := binomialRoll(rng, stack.Count, foodRotChance)
			if amount <= 0 {
				continue
			}
			if err := tx.RemoveTileItem(tile.X, tile.Y, tile.Z, it.ID, amount); err != nil {
				return rotted, err
			}
			if err := tx.AddTileItem(tile.X, tile.Y, tile.Z, "rotten_food", amount); err != nil {
				return rotted, err
			}
			rotted += amount
		}
	}
	return rotted, nil
}

// TickStorms rolls a 10% storm chance per region and damages non-HQ,
// storm-vulnerable buildings in affected regions.
//
// Coffee: bin/tick_day/storms
func TickStorms(tx *store.Tx, d *data.Data, now time.Time, rng *Rand) (hit, destroyed int, err error) {
	tiles, err := tx.ExteriorTilesWithBuildings()
	if err != nil {
		return 0, 0, err
	}
	regionAffected := make(map[string]bool)

	for _, tile := range tiles {
		stormed, seen := regionAffected[tile.Region]
		if !seen {
			stormed = rng.Float64() < stormRegionChance
			regionAffected[tile.Region] = stormed
		}
		if !stormed || tile.HQ {
			continue
		}
		b := d.Buildings[tile.Building]
		if b == nil || b.HasTag("no_storm_damage") {
			continue
		}
		damage := rng.IntN(15) - 5
		if b.HasTag("reduced_storm_damage") {
			damage -= 3
		}
		if damage <= 0 {
			continue
		}

		isDestroyed := damage >= tile.HP
		if !isDestroyed {
			if err := tx.UpdateTileHP(tile.X, tile.Y, tile.Z, -damage, max(tile.HP, b.MaxHP())); err != nil {
				return hit, destroyed, err
			}
		}

		payload := MessagePayload{
			Building:  tile.Building,
			Damage:    damage,
			Destroyed: isDestroyed,
		}
		if err := SendMessageCoords(tx, rng, now, "storm_damage_building_exterior", nil, tile.X, tile.Y, 0, nil, "", "", payload); err != nil {
			return hit, destroyed, err
		}
		if err := SendMessageCoords(tx, rng, now, "storm_damage_building_interior", nil, tile.X, tile.Y, 1, nil, "", "", payload); err != nil {
			return hit, destroyed, err
		}
		if isDestroyed {
			if err := RemoveBuilding(tx, d, now, tile); err != nil {
				return hit, destroyed, err
			}
			if err := recalculateTileRecoveries(tx, d, now, tile); err != nil {
				return hit, destroyed, err
			}
			destroyed++
		}
		hit++
	}
	return hit, destroyed, nil
}

// TickDecayDroppedItems removes 20% (binomial per unit) of items left on tiles
// whose building and terrain do not carry the inventory_doesnt_decay tag.
//
// Coffee: bin/tick_day/decay_dropped_items
func TickDecayDroppedItems(tx *store.Tx, d *data.Data, rng *Rand) (int, error) {
	tiles, err := tx.TilesWithItems()
	if err != nil {
		return 0, err
	}
	decayed := 0
	for _, tile := range tiles {
		building, terrain := ResolveTileBuildingAndTerrain(d, tile)
		if (building != nil && building.HasTag("inventory_doesnt_decay")) ||
			(terrain != nil && terrain.HasTag("inventory_doesnt_decay")) {
			continue
		}
		items, err := tx.TileItems(tile.X, tile.Y, tile.Z)
		if err != nil {
			return decayed, err
		}
		for _, stack := range items {
			loss := binomialRoll(rng, stack.Count, itemDecayChance)
			if loss <= 0 {
				continue
			}
			if err := tx.RemoveTileItem(tile.X, tile.Y, tile.Z, stack.ItemID, loss); err != nil {
				return decayed, err
			}
			decayed += loss
		}
	}
	return decayed, nil
}

// TickHunger feeds active living players who carry any food item (preserving
// the auto-eat behavior of bin/tick_day/hunger) or otherwise deducts hunger
// (and HP/max HP once hunger reaches 0).
//
// Coffee: bin/tick_day/hunger
func TickHunger(tx *store.Tx, d *data.Data, now time.Time, rng *Rand) (autoAte, hungered int, err error) {
	since := now.UTC().Add(-hungerActiveWindow)
	players, err := tx.ActiveLivingPlayers(since)
	if err != nil {
		return 0, 0, err
	}
	for _, c := range players {
		items, err := tx.CharacterItems(c.ID)
		if err != nil {
			return autoAte, hungered, err
		}
		var food *data.Item
		for _, stack := range items {
			if stack.Count < 1 {
				continue
			}
			if it := d.Items[stack.ItemID]; it != nil && it.HasTag("food") {
				food = it
				break
			}
		}
		if food != nil {
			if err := tx.RemoveCharacterItem(c.ID, food.ID, 1); err != nil {
				return autoAte, hungered, err
			}
			if err := SendMessage(tx, rng, now, "autoeat", c, c.ID, "", "", MessagePayload{Food: food.ID}); err != nil {
				return autoAte, hungered, err
			}
			autoAte++
			continue
		}

		hungerLost := boundLoss(1, c.Hunger, 0)
		hpLost := 0
		maxHPLost := 0
		if c.Hunger <= 0 {
			hpLost = boundLoss(hungerHPLoss, c.HP, 0)
			maxHPLost = boundLoss(hungerMaxHPLoss, c.HPMax, hungerMinMaxHP)
		}
		if err := tx.ApplyHungerLoss(c.ID, hungerLost, hpLost, maxHPLost); err != nil {
			return autoAte, hungered, err
		}
		hungered++
	}
	return autoAte, hungered, nil
}

// binomialExactLimit is the largest trial count binomialRoll simulates one
// unit at a time. Above it, the normal approximation is used so the cost of a
// roll does not grow with the stack size (issue #8).
const binomialExactLimit = 1000

// binomialRoll returns the number of successes in trials independent trials
// that each succeed with the given probability. Stacks up to
// binomialExactLimit roll each unit, as bin/tick_day did; larger stacks draw
// from the normal approximation N(np, np(1-p)), rounded and clamped to
// [0, trials], in constant time.
//
// Coffee: bin/tick_day/rot_food
func binomialRoll(rng *Rand, trials int, probability float64) int {
	if trials <= 0 || probability <= 0 {
		return 0
	}
	if probability >= 1 {
		return trials
	}
	if trials > binomialExactLimit {
		n := float64(trials)
		mean := n * probability
		sd := math.Sqrt(mean * (1 - probability))
		k := math.Round(mean + sd*rng.NormFloat64())
		return int(min(max(k, 0), n))
	}
	successes := 0
	for range trials {
		if rng.Float64() < probability {
			successes++
		}
	}
	return successes
}

func boundLoss(loss, current, minVal int) int {
	if current <= minVal {
		return 0
	}
	if current-loss < minVal {
		return current - minVal
	}
	return loss
}
