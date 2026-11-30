// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"slices"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// actionContext bundles preloaded state for executing a single player action.
type actionContext struct {
	tx      *store.Tx
	d       *data.Data
	now     time.Time
	season  data.Season
	rng     *Rand
	char    *store.Character
	skills  map[string]bool
	inv     map[string]int
	items   []store.ItemStack
	tile    *store.Tile
	actions *AvailableActions
	params  ActionParams
}

// AllActionKeys returns a sorted copy of all 25 action keys accepted by ExecuteAction.
func AllActionKeys() []string {
	return []string{
		"attack_building",
		"attack_player",
		"build",
		"chop",
		"craft",
		"dig",
		"drop",
		"field_harvest",
		"field_sow",
		"field_water",
		"fill",
		"give_building",
		"give_player",
		"kick_out",
		"quarry",
		"repair",
		"revive_self",
		"sacrifice",
		"search",
		"settlement_join",
		"settlement_kick",
		"take_building",
		"use_player",
		"use_self",
		"write",
	}
}

// AvailableActionKeys returns the sorted list of action keys currently offered in a.
func AvailableActionKeys(a *AvailableActions) []string {
	if a == nil {
		return []string{}
	}
	var out []string
	if a.AttackBuilding != nil {
		out = append(out, "attack_building")
	}
	if a.AttackPlayer != nil {
		out = append(out, "attack_player")
	}
	if a.Build != nil {
		out = append(out, "build")
	}
	if a.Chop != nil {
		out = append(out, "chop")
	}
	if a.Craft != nil {
		out = append(out, "craft")
	}
	if a.Dig != nil {
		out = append(out, "dig")
	}
	if a.Drop != nil {
		out = append(out, "drop")
	}
	if a.FieldHarvest != nil {
		out = append(out, "field_harvest")
	}
	if a.FieldSow != nil {
		out = append(out, "field_sow")
	}
	if a.FieldWater != nil {
		out = append(out, "field_water")
	}
	if a.Fill != nil {
		out = append(out, "fill")
	}
	if a.GiveBuilding != nil {
		out = append(out, "give_building")
	}
	if a.GivePlayer != nil {
		out = append(out, "give_player")
	}
	if a.KickOut != nil {
		out = append(out, "kick_out")
	}
	if a.Quarry != nil {
		out = append(out, "quarry")
	}
	if a.Repair != nil {
		out = append(out, "repair")
	}
	if a.ReviveSelf != nil {
		out = append(out, "revive_self")
	}
	if a.Sacrifice != nil {
		out = append(out, "sacrifice")
	}
	if a.Search != nil {
		out = append(out, "search")
	}
	if a.SettlementJoin != nil {
		out = append(out, "settlement_join")
	}
	if a.SettlementKick != nil {
		out = append(out, "settlement_kick")
	}
	if a.TakeBuilding != nil {
		out = append(out, "take_building")
	}
	if a.UsePlayer != nil {
		out = append(out, "use_player")
	}
	if a.UseSelf != nil {
		out = append(out, "use_self")
	}
	if a.Write != nil {
		out = append(out, "write")
	}
	if out == nil {
		return []string{}
	}
	return out
}

// ExecuteAction dispatches a player action submitted to POST /game/actions/{action_key}.
//
// Coffee: apps/game/routes/actions.coffee
func ExecuteAction(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, charID int, actionKey string, params ActionParams) (ActionResult, error) {
	now = now.UTC()
	gt := Calendar(now)
	cutoff := ActivePlayerCutoff(now)

	char, err := tx.CharacterByID(charID)
	if err != nil {
		return ActionResult{}, err
	}
	skills, err := loadSkillSet(tx, char.ID)
	if err != nil {
		return ActionResult{}, err
	}
	inv, items, err := loadItemMap(tx, char.ID)
	if err != nil {
		return ActionResult{}, err
	}
	tile, err := loadTileOrSynthetic(tx, char.X, char.Y, char.Z)
	if err != nil {
		return ActionResult{}, err
	}
	tileItems, err := tx.TileItems(tile.X, tile.Y, tile.Z)
	if err != nil {
		return ActionResult{}, err
	}

	charsOnTile, err := tx.CharactersAt(tile.X, tile.Y, tile.Z)
	if err != nil {
		return ActionResult{}, err
	}
	var visiblePeople []*store.Character
	var creatures []*store.Character
	for _, c := range charsOnTile {
		if c.IsCreature {
			if d.Creatures[c.CreatureType] != nil {
				creatures = append(creatures, c)
			}
			continue
		}
		if c.ID != char.ID && IsVisiblePlayer(c, cutoff) {
			visiblePeople = append(visiblePeople, c)
		}
	}

	var tileSettlement *store.Settlement
	if tile.SettlementID != 0 {
		s, err := tx.SettlementByID(tile.SettlementID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return ActionResult{}, err
		}
		tileSettlement = s
	}

	var dazedMembers []*store.Character
	if tileSettlement != nil && tileSettlement.LeaderID == char.ID && tile.Building == "totem" {
		dazedMembers, err = tx.DazedPlayersInSettlement(tileSettlement.ID)
		if err != nil {
			return ActionResult{}, err
		}
	}

	avail := ComputeAvailableActions(ActionInput{
		Data:           d,
		Now:            now,
		Season:         gt.Season,
		Character:      char,
		Skills:         skills,
		Items:          items,
		Tile:           tile,
		TileItems:      tileItems,
		VisiblePeople:  visiblePeople,
		Creatures:      creatures,
		TileSettlement: tileSettlement,
		DazedMembers:   dazedMembers,
	})

	ctx := &actionContext{
		tx:      tx,
		d:       d,
		now:     now,
		season:  gt.Season,
		rng:     rng,
		char:    char,
		skills:  skills,
		inv:     inv,
		items:   items,
		tile:    tile,
		actions: avail,
		params:  params,
	}

	allowWhileDazed := actionKey == "revive_self"
	if char.HP <= 0 && !allowWhileDazed {
		return ActionResult{}, userError("You cannot do that while dazed.")
	}

	switch actionKey {
	case "search":
		if avail.Search == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(avail.Search.AP, ctx.execSearch)
	case "drop":
		if avail.Drop == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(0, ctx.execDrop)
	case "give_player":
		if avail.GivePlayer == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(0, ctx.execGivePlayer)
	case "give_building":
		if avail.GiveBuilding == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(0, ctx.execGiveBuilding)
	case "take_building":
		if avail.TakeBuilding == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(0, ctx.execTakeBuilding)
	case "write":
		if avail.Write == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(avail.Write.AP, ctx.execWrite)
	case "attack_player":
		if avail.AttackPlayer == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(avail.AttackPlayer.AP, ctx.execAttackPlayer)
	case "attack_building":
		if avail.AttackBuilding == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(avail.AttackBuilding.AP, ctx.execAttackBuilding)
	case "use_self":
		if avail.UseSelf == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(avail.UseSelf.AP, ctx.execUseSelf)
	case "use_player":
		if avail.UsePlayer == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(avail.UsePlayer.AP, ctx.execUsePlayer)
	case "revive_self":
		if avail.ReviveSelf == nil || avail.ReviveSelf.StartingHP <= 0 {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(avail.ReviveSelf.AP, ctx.execReviveSelf)
	case "craft":
		if avail.Craft == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(0, ctx.execCraft)
	case "build":
		if avail.Build == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		if err := ctx.admit(); err != nil {
			return ActionResult{}, err
		}
		return ctx.execBuild()
	case "repair":
		if avail.Repair == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(0, ctx.execRepair)
	case "chop":
		if avail.Chop == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(0, ctx.execChop)
	case "quarry":
		if avail.Quarry == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(0, ctx.execQuarry)
	case "sacrifice":
		if avail.Sacrifice == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(0, ctx.execSacrifice)
	case "dig":
		if avail.Dig == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(0, ctx.execDig)
	case "fill":
		if avail.Fill == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(avail.Fill.AP, ctx.execFill)
	case "field_sow":
		if avail.FieldSow == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(0, ctx.execFieldSow)
	case "field_water":
		if avail.FieldWater == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(0, ctx.execFieldWater)
	case "field_harvest":
		if avail.FieldHarvest == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(0, ctx.execFieldHarvest)
	case "settlement_join":
		if avail.SettlementJoin == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(avail.SettlementJoin.AP, ctx.execSettlementJoin)
	case "settlement_kick":
		if avail.SettlementKick == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(avail.SettlementKick.AP, ctx.execSettlementKick)
	case "kick_out":
		if avail.KickOut == nil {
			return ActionResult{}, userError("Invalid Action")
		}
		return ctx.execWithAP(avail.KickOut.AP, ctx.execKickOut)
	default:
		return ActionResult{}, userError("Invalid Action")
	}
}

// admit calls params.Admit, if set, once the action has passed its
// availability, daze, and AP checks and immediately before it runs.
//
// Coffee: apps/game/routes/actions.coffee
func (c *actionContext) admit() error {
	if c.params.Admit == nil {
		return nil
	}
	return c.params.Admit()
}

// execWithAP checks that the character has ap AP, admits the action, runs fn,
// and charges ap on success. An ap of 0 skips the AP check and charge.
func (c *actionContext) execWithAP(ap int, fn func() error) (ActionResult, error) {
	if ap > 0 && c.char.APMilli < ap*1000 {
		return ActionResult{}, userError("You don't have enough AP.")
	}
	if err := c.admit(); err != nil {
		return ActionResult{}, err
	}
	if err := fn(); err != nil {
		return ActionResult{}, err
	}
	if ap > 0 {
		if err := ChargeAP(c.tx, c.char, float64(ap), c.now); err != nil {
			return ActionResult{}, err
		}
	}
	return ActionResult{}, nil
}

// execSearch searches the current tile for terrain loot or abandoned items.
//
// Coffee: data/actions/search.coffee
// Coffee: commands/increment_search.coffee
func (c *actionContext) execSearch() error {
	_, resTerrain := ResolveTileBuildingAndTerrain(c.d, c.tile)
	if resTerrain == nil || len(resTerrain.SearchOdds) == 0 {
		return SendMessage(c.tx, c.rng, c.now, "search", c.char, c.char.ID, "", "", MessagePayload{
			Unsearchable: true,
		})
	}

	baseTerrain := c.d.Terrains[c.tile.Terrain]
	if baseTerrain == nil {
		baseTerrain = resTerrain
	}

	rollLoot := func(searches int, increment bool) (string, float64, error) {
		odds := DefineLootTable(baseTerrain.SearchOdds, searches, !baseTerrain.SearchNoDiminishing)
		for k, v := range odds {
			if it := c.d.Items[k]; it != nil {
				odds[k] = it.ModifySearchOdds(c.season, v)
			}
		}
		itemID, totalOdds, err := ProcessLootTable(odds, c.rng)
		if err != nil {
			return "", 0, err
		}
		if increment && itemID != "" {
			if _, err := c.tx.EnsureTile(c.tile.X, c.tile.Y, c.tile.Z, defaultTerrainForZ(c.tile.Z)); err != nil {
				return "", 0, err
			}
			if err := c.tx.IncrementTileSearches(c.tile.X, c.tile.Y, c.tile.Z); err != nil {
				return "", 0, err
			}
			c.tile.Searches++
		}
		return itemID, totalOdds, nil
	}

	foundID, totalOdds, err := rollLoot(c.tile.Searches, true)
	if err != nil {
		return err
	}
	count := 1
	abandoned := false

	if foundID == "" {
		tileItems, err := c.tx.TileItems(c.tile.X, c.tile.Y, c.tile.Z)
		if err != nil {
			return err
		}
		if len(tileItems) > 0 {
			st := tileItems[c.rng.IntN(len(tileItems))]
			maxTake := st.Count
			if maxTake > 10 {
				maxTake = 10
			}
			count = c.rng.IntN(maxTake) + 1
			foundID = st.ItemID
			abandoned = true
		}
	}

	var totalOddsPtr *float64
	if c.skills["foraging"] {
		v := totalOdds
		totalOddsPtr = &v
	}

	if foundID == "" {
		return SendMessage(c.tx, c.rng, c.now, "search", c.char, c.char.ID, "", "", MessagePayload{
			TotalOdds: totalOddsPtr,
		})
	}

	if abandoned {
		if err := c.tx.RemoveTileItem(c.tile.X, c.tile.Y, c.tile.Z, foundID, count); err != nil {
			return err
		}
	}
	if err := c.tx.AddCharacterItem(c.char.ID, foundID, count); err != nil {
		return err
	}

	// Shrink terrain if non-abandoned search exhausted the loot table.
	if !abandoned && baseTerrain.ShrinkTarget != "" {
		_, previewTotal, err := rollLoot(c.tile.Searches, false)
		if err != nil {
			return err
		}
		if previewTotal <= 0 {
			if err := c.tx.SetTileTerrain(c.tile.X, c.tile.Y, c.tile.Z, baseTerrain.ShrinkTarget); err != nil {
				return err
			}
			c.tile.Terrain = baseTerrain.ShrinkTarget
		}
	}

	if err := SendMessage(c.tx, c.rng, c.now, "search", c.char, c.char.ID, "", "", MessagePayload{
		Item:      foundID,
		Count:     count,
		Abandoned: abandoned,
		TotalOdds: totalOddsPtr,
	}); err != nil {
		return err
	}
	return c.tx.GiveXP(c.char.ID, "wanderer", 1)
}

// execDrop drops items from the character's inventory onto the current tile.
//
// Coffee: data/actions/drop.coffee
func (c *actionContext) execDrop() error {
	it := c.d.Items[c.params.Item]
	qty := c.params.Count
	if qty <= 0 {
		return userError("Invalid Quantity")
	}
	if it == nil || it.NoDrop || it.Intrinsic {
		return userError("Invalid Item")
	}

	if _, err := Take(c.tx, c.d, c.now, c.rng, c.char, c.tile, TakeSpec{
		Items: map[string]int{it.ID: qty},
	}); err != nil {
		return err
	}
	if err := Give(c.tx, c.d, nil, c.tile, GiveSpec{
		Items: map[string]int{it.ID: qty},
	}); err != nil {
		return err
	}
	return SendMessage(c.tx, c.rng, c.now, "drop", c.char, c.char.ID, "", "", MessagePayload{
		Item:     it.ID,
		Quantity: qty,
	})
}

// execGivePlayer transfers items from the character to another living player on the same tile.
//
// Coffee: data/actions/give_player.coffee
func (c *actionContext) execGivePlayer() error {
	qty := c.params.Quantity
	if qty <= 0 {
		return userError("Invalid Quantity")
	}
	target, err := c.tx.CharacterByID(c.params.TargetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return userError("Invalid Target")
		}
		return err
	}
	if target.IsCreature || target.ID == c.char.ID {
		return userError("Invalid Target")
	}
	if target.X != c.char.X || target.Y != c.char.Y || target.Z != c.char.Z {
		return userError("Target Not Present")
	}
	if target.HP <= 0 {
		return userError("Target Is Dazed")
	}

	it := c.d.Items[c.params.Item]
	if it == nil || it.NoDrop || it.Intrinsic {
		return userError("Invalid Item")
	}
	if c.inv[it.ID] < qty {
		return userErrorf("You don't have %d %s to give away.", qty, it.Name)
	}

	_, targetItems, err := loadItemMap(c.tx, target.ID)
	if err != nil {
		return err
	}
	targetWeight := CalculateWeight(c.d, targetItems)
	if targetWeight+qty*it.Weight > MaxMoveWeight {
		return userErrorf("Giving that to %s would overburden them.", target.Name)
	}

	if err := c.tx.RemoveCharacterItem(c.char.ID, it.ID, qty); err != nil {
		return err
	}
	if err := c.tx.AddCharacterItem(target.ID, it.ID, qty); err != nil {
		return err
	}

	payload := MessagePayload{
		Item:       it.ID,
		Quantity:   qty,
		TargetID:   target.ID,
		TargetName: target.Name,
		TargetSlug: target.Slug,
	}
	if err := SendMessage(c.tx, c.rng, c.now, "give", c.char, c.char.ID, "", "", payload); err != nil {
		return err
	}
	if err := SendMessage(c.tx, c.rng, c.now, "given", c.char, target.ID, "", "", payload); err != nil {
		return err
	}
	return SendMessageNearby(c.tx, c.rng, c.now, "give_nearby", c.char, []int{c.char.ID, target.ID}, "", "", payload)
}

// execGiveBuilding deposits items from the character into the current building/stockpile.
//
// Coffee: data/actions/give_building.coffee
func (c *actionContext) execGiveBuilding() error {
	qty := c.params.Quantity
	if qty <= 0 {
		return userError("Invalid Quantity")
	}
	it := c.d.Items[c.params.Item]
	if it == nil || it.NoDrop || it.Intrinsic {
		return userError("Invalid Item")
	}
	if c.inv[it.ID] < qty {
		return userErrorf("You don't have %d %s to give away.", qty, it.Name)
	}

	if err := c.tx.RemoveCharacterItem(c.char.ID, it.ID, qty); err != nil {
		return err
	}
	if err := Give(c.tx, c.d, nil, c.tile, GiveSpec{
		Items: map[string]int{it.ID: qty},
	}); err != nil {
		return err
	}

	payload := MessagePayload{
		Item:     it.ID,
		Quantity: qty,
		Building: c.tile.Building,
	}
	if err := SendMessage(c.tx, c.rng, c.now, "give", c.char, c.char.ID, "", "", payload); err != nil {
		return err
	}
	return SendMessageNearby(c.tx, c.rng, c.now, "give_nearby", c.char, []int{c.char.ID}, "", "", payload)
}

// execTakeBuilding withdraws items from the current building/stockpile for 1 AP per item.
//
// Coffee: data/actions/take_building.coffee
func (c *actionContext) execTakeBuilding() error {
	qty := c.params.Quantity
	if qty <= 0 {
		return userError("Invalid Quantity")
	}
	it := c.d.Items[c.params.Item]
	if it == nil {
		return userError("Invalid Item")
	}
	b := c.d.Buildings[c.tile.Building]

	isGuarded := false
	if c.tile.SettlementID != 0 {
		chars, err := c.tx.CharactersAt(c.tile.X, c.tile.Y, c.tile.Z)
		if err != nil {
			return err
		}
		for _, p := range chars {
			if !p.IsCreature && p.HP > 0 && p.SettlementID == c.tile.SettlementID {
				isGuarded = true
				break
			}
		}
	}

	recipe := CraftRecipe{
		Takes: TakeSpec{
			AP:         qty,
			TileItems:  map[string]int{it.ID: qty},
			Membership: isGuarded && b != nil && slices.Contains(b.Tags, "guard_take"),
		},
		Gives: GiveSpec{
			Items: map[string]int{it.ID: qty},
		},
	}
	if _, err := ExecuteRecipe(c.tx, c.d, c.now, c.rng, c.char, c.tile, recipe); err != nil {
		return err
	}

	payload := MessagePayload{
		Item:     it.ID,
		Quantity: qty,
		Building: c.tile.Building,
	}
	if err := SendMessage(c.tx, c.rng, c.now, "take", c.char, c.char.ID, "", "", payload); err != nil {
		return err
	}
	return SendMessageNearby(c.tx, c.rng, c.now, "take_nearby", c.char, []int{c.char.ID}, "", "", payload)
}

// execWrite scratches a message onto the current building's exterior or interior walls.
//
// Coffee: data/actions/write.coffee
// Coffee: commands/write.coffee
func (c *actionContext) execWrite() error {
	if tooLong(c.params.Message, MaxWritingLength) {
		return userError("Message too long.")
	}
	if _, err := c.tx.EnsureTile(c.tile.X, c.tile.Y, c.tile.Z, defaultTerrainForZ(c.tile.Z)); err != nil {
		return err
	}
	if err := c.tx.SetTileWriting(c.tile.X, c.tile.Y, c.tile.Z, c.params.Message); err != nil {
		return err
	}
	payload := MessagePayload{
		Message:  c.params.Message,
		Building: c.tile.Building,
		Outside:  c.tile.Z == 0,
	}
	if err := SendMessage(c.tx, c.rng, c.now, "write", c.char, c.char.ID, "", "", payload); err != nil {
		return err
	}
	return SendMessageNearby(c.tx, c.rng, c.now, "write_nearby", c.char, []int{c.char.ID}, "", "", payload)
}

// execAttackPlayer attacks another player or creature on the same tile.
//
// Coffee: data/actions/attack_player.coffee
func (c *actionContext) execAttackPlayer() error {
	target, err := c.tx.CharacterByID(c.params.TargetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return userError("Invalid Target")
		}
		return err
	}
	if target.ID == c.char.ID || target.X != c.char.X || target.Y != c.char.Y || target.Z != c.char.Z {
		return userError("Invalid Target")
	}
	weapon := c.d.Items[c.params.Item]
	if weapon == nil || !weapon.HasTag("weapon") {
		return userError("Invalid Weapon")
	}
	if !weapon.Intrinsic && c.inv[weapon.ID] <= 0 {
		return userErrorf("You don't have a %s.", weapon.Name)
	}
	if target.HP < 1 {
		return userError("Your target is already knocked out.")
	}
	return Attack(c.tx, c.d, c.now, c.rng, c.char, target, c.tile, weapon)
}

// execAttackBuilding attacks the building on the current exterior tile.
//
// Coffee: data/actions/attack_building.coffee
func (c *actionContext) execAttackBuilding() error {
	weapon := c.d.Items[c.params.Item]
	if weapon == nil || !weapon.HasTag("weapon") {
		return userError("Invalid Weapon")
	}
	if !weapon.Intrinsic && c.inv[weapon.ID] <= 0 {
		return userErrorf("You don't have a %s.", weapon.Name)
	}
	if !weapon.HasTag("attack:building") {
		return userError("That weapon cannot damage a building.")
	}
	if c.tile.SettlementID != 0 {
		chars, err := c.tx.CharactersAt(c.tile.X, c.tile.Y, c.tile.Z)
		if err != nil {
			return err
		}
		for _, p := range chars {
			if p.IsCreature || p.ID == c.char.ID {
				continue
			}
			if p.HP > 0 && p.SettlementID == c.tile.SettlementID && !p.SettlementProvisional {
				return userError("This building is being protected by members of the settlement!")
			}
		}
	}
	return DamageBuilding(c.tx, c.d, c.now, c.rng, c.char, c.tile, weapon)
}

// execUseSelf uses an inventory item on the character themselves.
//
// Coffee: data/actions/use_self.coffee
func (c *actionContext) execUseSelf() error {
	it := c.d.Items[c.params.Item]
	if it == nil || !it.HasTag("usable") {
		return userError("Invalid item.")
	}
	if c.inv[it.ID] <= 0 {
		return userErrorf("You don't have a %s.", it.Name)
	}
	return UseItem(c.tx, c.d, c.now, c.rng, c.char, c.char, it, c.tile)
}

// execUsePlayer uses an inventory item on another player on the same tile.
//
// Coffee: data/actions/use_player.coffee
func (c *actionContext) execUsePlayer() error {
	target, err := c.tx.CharacterByID(c.params.TargetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return userError("Invalid target.")
		}
		return err
	}
	if target.IsCreature || target.X != c.char.X || target.Y != c.char.Y || target.Z != c.char.Z {
		return userError("Invalid target.")
	}
	it := c.d.Items[c.params.Item]
	if it == nil || !it.HasTag("usable") {
		return userError("Invalid item.")
	}
	if c.inv[it.ID] <= 0 {
		return userErrorf("You don't have a %s.", it.Name)
	}
	return UseItem(c.tx, c.d, c.now, c.rng, c.char, target, it, c.tile)
}

// execReviveSelf recovers a dazed player either from a healer's revive or after 24 hours.
//
// Coffee: data/actions/revive_self.coffee
func (c *actionContext) execReviveSelf() error {
	startHP := c.actions.ReviveSelf.StartingHP
	if err := c.tx.ReviveCharacter(c.char.ID, startHP, c.now); err != nil {
		return err
	}
	c.char.HP = startHP
	c.char.RevivableHP = nil

	// Recalculate hourly AP recovery now that the character is no longer dazed.
	occupants, err := visibleOccupantCount(c.tx, c.tile.X, c.tile.Y, c.tile.Z, ActivePlayerCutoff(c.now), c.char)
	if err != nil {
		return err
	}
	rec := CalculateRecovery(c.d, c.char, c.skills, c.tile, occupants)
	if err := c.tx.UpdateCharacterRecovery(c.char.ID, int(rec*1000.0+0.5)); err != nil {
		return err
	}

	if err := SendMessage(c.tx, c.rng, c.now, "revived", c.char, c.char.ID, "", "", MessagePayload{
		Amount: startHP,
	}); err != nil {
		return err
	}
	return SendMessageNearby(c.tx, c.rng, c.now, "revive_nearby", c.char, []int{c.char.ID}, "", "", MessagePayload{
		Amount:     startHP,
		TargetID:   c.char.ID,
		TargetName: c.char.Name,
		TargetSlug: c.char.Slug,
	})
}

// execCraft crafts an item using its effective recipe (including hospital/workshop AP reductions).
//
// Coffee: data/actions/craft.coffee
func (c *actionContext) execCraft() error {
	it := c.d.Items[c.params.Recipe]
	if it == nil || it.Craft == nil {
		return userError("Invalid Recipe")
	}
	rec := EffectiveCraftRecipe(c.skills, c.tile, it)
	if rec.Takes.Developer {
		return userError("Invalid Recipe")
	}
	res, err := ExecuteRecipe(c.tx, c.d, c.now, c.rng, c.char, c.tile, CraftRecipe{
		Takes: takeSpecFromRecipe(rec.Takes),
		Gives: giveSpecFromRecipe(rec.Gives),
	})
	if err != nil {
		return err
	}
	return SendMessage(c.tx, c.rng, c.now, "craft", c.char, c.char.ID, "", "", MessagePayload{
		Gives: &MessageGives{
			Items: rec.Gives.Items,
		},
		Broken: BrokenField{Items: res.BrokenItems},
	})
}

// execBuild constructs or upgrades a building on the current exterior tile.
// Building a totem redirects to /game/settle instead of executing directly.
//
// Coffee: data/actions/build.coffee
func (c *actionContext) execBuild() (ActionResult, error) {
	if c.tile.Z != 0 {
		return ActionResult{}, userError("You cannot build a building inside a building.")
	}
	allowed := false
	for _, opt := range c.actions.Build.Buildings {
		if opt.Value == c.params.Building {
			allowed = true
			break
		}
	}
	b := c.d.Buildings[c.params.Building]
	if !allowed || b == nil || b.Build == nil {
		return ActionResult{}, userError("Invalid Building")
	}
	if c.tile.Building != "" && !b.Upgrade {
		return ActionResult{}, userError("There is already a building here.")
	}
	tr := c.d.Terrains[c.tile.Terrain]
	if tr == nil || len(tr.Buildable) == 0 {
		return ActionResult{}, userError("Nothing can be built here.")
	}
	if !tr.CanBuildSize(b.Size) {
		return ActionResult{}, userError("You cannot build that here.")
	}
	if b.BuildRedirectsToSettle {
		return ActionResult{Redirect: "/game/settle"}, nil
	}
	if c.tile.SettlementID != 0 {
		if c.char.SettlementID != c.tile.SettlementID || c.char.SettlementProvisional {
			return ActionResult{}, userError("You must be a non-provisional member of this settlement to build here.")
		}
	}

	recipe := CraftRecipe{
		Validate: func() error {
			if b.BuildSpringOnly && c.season != data.Spring {
				return userError("Fields can only be prepared in the spring.")
			}
			if b.BuildMaxOveruse > 0 && c.tile.OveruseTenths > b.BuildMaxOveruse*10 {
				return userError("This land has been overfarmed; no crops can be grown here until the land recovers.")
			}
			return nil
		},
		Takes: takeSpecFromRecipe(b.Build.Takes),
		Gives: giveSpecFromRecipe(b.Build.Gives),
	}
	res, err := ExecuteRecipe(c.tx, c.d, c.now, c.rng, c.char, c.tile, recipe)
	if err != nil {
		return ActionResult{}, err
	}
	if err := CreateBuilding(c.tx, c.tile, b, false); err != nil {
		return ActionResult{}, err
	}
	if b.Recovery.Present {
		if err := recalculateTileRecoveries(c.tx, c.d, c.now, c.tile); err != nil {
			return ActionResult{}, err
		}
	}

	payload := MessagePayload{
		Building: b.ID,
		Gives: &MessageGives{
			Items:  b.Build.Gives.Items,
			TileHP: b.Build.Gives.TileHP,
		},
		Broken: BrokenField{Items: res.BrokenItems},
	}
	if err := SendMessage(c.tx, c.rng, c.now, "built", c.char, c.char.ID, "", "", payload); err != nil {
		return ActionResult{}, err
	}
	if err := SendMessageNearby(c.tx, c.rng, c.now, "built_nearby", c.char, []int{c.char.ID}, "", "", payload); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{}, nil
}

// execRepair repairs (or refuels, e.g. campfire) the building on the current tile.
//
// Coffee: data/actions/repair.coffee
func (c *actionContext) execRepair() error {
	b := c.d.Buildings[c.tile.Building]
	if b == nil || b.Repair == nil || c.tile.HP >= b.MaxHP() {
		return userError("You cannot repair this building right now.")
	}
	res, err := ExecuteRecipe(c.tx, c.d, c.now, c.rng, c.char, c.tile, CraftRecipe{
		Takes: takeSpecFromRecipe(b.Repair.Takes),
		Gives: giveSpecFromRecipe(b.Repair.Gives),
	})
	if err != nil {
		return err
	}
	payload := MessagePayload{
		Building: b.ID,
		Gives: &MessageGives{
			TileHP: b.Repair.Gives.TileHP,
		},
		Broken: BrokenField{Items: res.BrokenItems},
	}
	if err := SendMessage(c.tx, c.rng, c.now, "repair", c.char, c.char.ID, "", "", payload); err != nil {
		return err
	}
	return SendMessageNearby(c.tx, c.rng, c.now, "repair_nearby", c.char, []int{c.char.ID}, "", "", payload)
}

// execChop chops down a tree for a log, with a 12% chance to shrink the forest tile.
//
// Coffee: data/actions/chop.coffee
func (c *actionContext) execChop() error {
	const chopShrinkOdds = 0.12
	var tool *data.Item
	for _, st := range c.items {
		if st.Count <= 0 {
			continue
		}
		if it := c.d.Items[st.ItemID]; it != nil && it.HasTag("chop") {
			tool = it
			break
		}
	}
	if tool == nil {
		return userError("You have nothing to chop down a tree with.")
	}

	newTerrain := ""
	if tr := c.d.Terrains[c.tile.Terrain]; tr != nil && tr.ShrinkTarget != "" && c.rng.Float64() < chopShrinkOdds {
		newTerrain = tr.ShrinkTarget
	}

	res, err := ExecuteRecipe(c.tx, c.d, c.now, c.rng, c.char, c.tile, CraftRecipe{
		Takes: TakeSpec{
			Tools: []string{tool.ID},
			AP:    c.actions.Chop.AP,
		},
		Gives: GiveSpec{
			Terrain: newTerrain,
			Items:   map[string]int{"log": 1},
			XP:      map[string]int{"wanderer": 2},
		},
	})
	if err != nil {
		return err
	}
	return SendMessage(c.tx, c.rng, c.now, "chop", c.char, c.char.ID, "", "", MessagePayload{
		Tool:   tool.ID,
		Broken: BrokenField{Flag: len(res.BrokenItems) > 0},
		Shrank: newTerrain != "",
	})
}

// execQuarry attempts to quarry a boulder (50% chance) with a pick and quarrying skill.
//
// Coffee: data/actions/quarry.coffee
func (c *actionContext) execQuarry() error {
	const quarryChance = 0.5
	var tool *data.Item
	for _, st := range c.items {
		if st.Count <= 0 {
			continue
		}
		if it := c.d.Items[st.ItemID]; it != nil && it.HasTag("quarry") {
			tool = it
			break
		}
	}
	if tool == nil {
		return userError("You need a pick to quarry here.")
	}

	recipe := CraftRecipe{
		Takes: TakeSpec{
			Tools: []string{tool.ID},
			Skill: "quarrying",
			AP:    c.actions.Quarry.AP,
		},
	}
	success := c.rng.Float64() < quarryChance
	if success {
		recipe.Gives = GiveSpec{
			Items: map[string]int{"boulder": 1},
			XP:    map[string]int{"crafter": 3},
		}
	}
	res, err := ExecuteRecipe(c.tx, c.d, c.now, c.rng, c.char, c.tile, recipe)
	if err != nil {
		return err
	}
	return SendMessage(c.tx, c.rng, c.now, "quarry", c.char, c.char.ID, "", "", MessagePayload{
		Success: success,
		Tool:    tool.ID,
		Broken:  BrokenField{Flag: len(res.BrokenItems) > 0},
	})
}

// execSacrifice sacrifices accepted items at a settlement shrine to earn settlement favor.
//
// Coffee: data/actions/sacrifice.coffee
func (c *actionContext) execSacrifice() error {
	b := c.d.Buildings[c.tile.Building]
	if b == nil {
		return userError("Invalid Sacrifice")
	}
	spec, ok := b.Sacrifice[c.params.Item]
	if !ok {
		return userError("Invalid Sacrifice")
	}

	_, err := ExecuteRecipe(c.tx, c.d, c.now, c.rng, c.char, c.tile, CraftRecipe{
		Takes: TakeSpec{
			AP:    c.actions.Sacrifice.AP,
			Items: map[string]int{c.params.Item: spec.Count},
		},
		Gives: GiveSpec{
			Favor: spec.Favor,
		},
	})
	if err != nil {
		return err
	}
	return SendMessageSettlement(c.tx, c.rng, c.now, "sacrifice", c.char, c.tile.SettlementID, nil, "", "", MessagePayload{
		Item:  c.params.Item,
		Count: spec.Count,
		Favor: spec.Favor,
	})
}

// execDig digs for items (onions, etc.) on diggable terrain with a spade.
//
// Coffee: data/actions/dig.coffee
func (c *actionContext) execDig() error {
	tr := c.d.Terrains[c.tile.Terrain]
	if tr == nil || len(tr.DigOdds) == 0 {
		return userError("This terrain does not support digging.")
	}
	odds := DefineLootTable(tr.DigOdds, c.tile.Searches, true)
	foundID, _, err := ProcessLootTable(odds, c.rng)
	if err != nil {
		return err
	}

	recipe := CraftRecipe{
		Takes: TakeSpec{
			AP:    2,
			Tools: []string{"spade"},
		},
	}
	if foundID != "" {
		recipe.Gives = GiveSpec{
			Items: map[string]int{foundID: 1},
			XP:    map[string]int{"wanderer": 1},
		}
	}
	res, err := ExecuteRecipe(c.tx, c.d, c.now, c.rng, c.char, c.tile, recipe)
	if err != nil {
		return err
	}
	if foundID != "" {
		if _, err := c.tx.EnsureTile(c.tile.X, c.tile.Y, c.tile.Z, defaultTerrainForZ(c.tile.Z)); err != nil {
			return err
		}
		if err := c.tx.IncrementTileSearches(c.tile.X, c.tile.Y, c.tile.Z); err != nil {
			return err
		}
	}
	brokenSingle := ""
	if len(res.BrokenItems) > 0 {
		brokenSingle = res.BrokenItems[0]
	}
	return SendMessage(c.tx, c.rng, c.now, "dig", c.char, c.char.ID, "", "", MessagePayload{
		Found:      foundID,
		Broken:     BrokenField{Flag: len(res.BrokenItems) > 0},
		BrokenItem: brokenSingle,
	})
}

// execFill fills an empty pot with water at a freshwater terrain.
//
// Coffee: data/actions/fill.coffee
func (c *actionContext) execFill() error {
	if _, err := ExecuteRecipe(c.tx, c.d, c.now, c.rng, c.char, c.tile, CraftRecipe{
		Takes: TakeSpec{
			Items: map[string]int{"pot": 1},
		},
		Gives: GiveSpec{
			Items: map[string]int{"pot_water": 1},
			XP:    map[string]int{"wanderer": 1},
		},
	}); err != nil {
		return err
	}
	return SendMessage(c.tx, c.rng, c.now, "fill", c.char, c.char.ID, "", "", MessagePayload{})
}

// execFieldSow sows 10 plantable seeds (e.g. wheat) into a prepared field.
//
// Coffee: data/actions/field_sow.coffee
// Coffee: commands/increase_overuse.coffee
func (c *actionContext) execFieldSow() error {
	const (
		sowCount         = 10
		sowAP            = 15
		sowGrowth        = 1
		sowOveruseTenths = 120 // +12.0 overuse
	)
	it := c.d.Items[c.params.Item]
	if it == nil || !it.HasTag("plantable") || c.inv[it.ID] <= sowCount {
		return userError("Invalid Item")
	}

	if _, err := ExecuteRecipe(c.tx, c.d, c.now, c.rng, c.char, c.tile, CraftRecipe{
		Takes: TakeSpec{
			AP:      sowAP,
			Skill:   "agriculture",
			Seasons: []data.Season{data.Spring, data.Summer},
			Items:   map[string]int{it.ID: sowCount},
		},
		Gives: GiveSpec{
			TileHP: sowGrowth,
			XP:     map[string]int{"herbalist": 5},
		},
	}); err != nil {
		return err
	}
	if err := c.tx.AddTileOveruse(c.tile.X, c.tile.Y, c.tile.Z, sowOveruseTenths); err != nil {
		return err
	}
	return SendMessage(c.tx, c.rng, c.now, "sow", c.char, c.char.ID, "", "", MessagePayload{})
}

// execFieldWater waters a sown field in Spring/Summer, adding +3 HP and marking watered.
//
// Coffee: data/actions/field_water.coffee
// Coffee: commands/water_field.coffee
func (c *actionContext) execFieldWater() error {
	const (
		waterAP     = 1
		waterGrowth = 3
	)
	if c.tile.Watered {
		return userError("Already Watered")
	}
	it := c.d.Items[c.params.Item]
	if it == nil || !it.HasTag("water") || c.inv[it.ID] <= 0 {
		return userError("Invalid Item")
	}
	b := c.d.Buildings[c.tile.Building]
	growth := waterGrowth
	if b != nil && c.tile.HP+growth > b.MaxHP() {
		growth = b.MaxHP() - c.tile.HP
		if growth < 0 {
			growth = 0
		}
	}

	givesItems := map[string]int{}
	if it.WaterFieldGives != "" {
		givesItems[it.WaterFieldGives] = 1
	}

	if _, err := ExecuteRecipe(c.tx, c.d, c.now, c.rng, c.char, c.tile, CraftRecipe{
		Takes: TakeSpec{
			AP:      waterAP,
			Seasons: []data.Season{data.Spring, data.Summer},
			Items:   map[string]int{it.ID: 1},
		},
		Gives: GiveSpec{
			TileHP: growth,
			Items:  givesItems,
			XP:     map[string]int{"herbalist": 3},
		},
	}); err != nil {
		return err
	}
	if err := c.tx.SetTileWatered(c.tile.X, c.tile.Y, c.tile.Z, true); err != nil {
		return err
	}
	return SendMessage(c.tx, c.rng, c.now, "water", c.char, c.char.ID, "", "", MessagePayload{})
}

// execFieldHarvest harvests up to 10 wheat from a field in Autumn, removing the field when depleted.
//
// Coffee: data/actions/field_harvest.coffee
func (c *actionContext) execFieldHarvest() error {
	const (
		harvestAP   = 16
		harvestSize = 10
	)
	it := c.d.Items[c.params.Item]
	if it == nil {
		return userError("Invalid Item")
	}
	if !it.HasTag("harvest") {
		return userError("That item cannot be used to harvest crops.")
	}

	ap := harvestAP
	if it.HasTag("harvest+") {
		ap = harvestAP / 2
	}
	prevHP := c.tile.HP
	amount := harvestSize
	if amount > prevHP {
		amount = prevHP
	}

	if _, err := ExecuteRecipe(c.tx, c.d, c.now, c.rng, c.char, c.tile, CraftRecipe{
		Takes: TakeSpec{
			AP:      ap,
			Skill:   "agriculture",
			Seasons: []data.Season{data.Autumn},
			Tools:   []string{it.ID},
			TileHP:  amount,
		},
		Gives: GiveSpec{
			Items: map[string]int{"wheat": amount},
			XP:    map[string]int{"herbalist": 4},
		},
	}); err != nil {
		return err
	}
	remaining := prevHP - amount
	if remaining <= 0 {
		if err := RemoveBuilding(c.tx, c.d, c.now, c.tile); err != nil {
			return err
		}
		remaining = 0
	}
	return SendMessage(c.tx, c.rng, c.now, "harvest", c.char, c.char.ID, "", "", MessagePayload{
		Amount:    amount,
		Remaining: remaining,
	})
}

// execSettlementJoin pledges allegiance to the settlement owning the current totem tile.
//
// Coffee: data/actions/settlement_join.coffee
func (c *actionContext) execSettlementJoin() error {
	if c.char.SettlementID != 0 {
		return userError("You already belong to a settlement.")
	}
	if c.tile.SettlementID == 0 {
		return userError("Invalid Settlement")
	}
	settlement, err := c.tx.SettlementByID(c.tile.SettlementID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return userError("Invalid Settlement")
		}
		return err
	}
	return JoinSettlement(c.tx, c.now, c.rng, c.char, settlement)
}

// execSettlementKick allows a settlement leader at the totem to remove a dazed member.
//
// Coffee: data/actions/settlement_kick.coffee
// Coffee: commands/remove_from_settlement.coffee
func (c *actionContext) execSettlementKick() error {
	target, err := c.tx.CharacterByID(c.params.TargetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return userError("Invalid Target")
		}
		return err
	}
	if target.IsCreature || target.ID == c.char.ID || target.SettlementID != c.tile.SettlementID || target.HP > 0 {
		return userError("Invalid Target")
	}
	if err := SendMessageSettlement(c.tx, c.rng, c.now, "kicked_from_settlement", c.char, c.tile.SettlementID, nil, "", "", MessagePayload{
		TargetID:   target.ID,
		TargetName: target.Name,
		TargetSlug: target.Slug,
	}); err != nil {
		return err
	}
	return c.tx.LeaveSettlement(c.tile.SettlementID, target.ID)
}

// execKickOut kicks a dazed player from an interior tile (z=1) back outside (z=0).
//
// Coffee: data/actions/kick_out.coffee
func (c *actionContext) execKickOut() error {
	target, err := c.tx.CharacterByID(c.params.TargetID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return userError("Invalid Target")
		}
		return err
	}
	if target.IsCreature || target.ID == c.char.ID || target.HP > 0 ||
		target.X != c.tile.X || target.Y != c.tile.Y || target.Z != 1 {
		return userError("Invalid Target")
	}
	if err := Teleport(c.tx, c.d, c.now, target, c.tile.X, c.tile.Y, 0); err != nil {
		return err
	}
	payload := MessagePayload{
		TargetID:   target.ID,
		TargetName: target.Name,
		TargetSlug: target.Slug,
		Building:   c.tile.Building,
	}
	if err := SendMessage(c.tx, c.rng, c.now, "kick_out", c.char, c.char.ID, "", "", payload); err != nil {
		return err
	}
	if err := SendMessage(c.tx, c.rng, c.now, "kicked", c.char, target.ID, "", "", payload); err != nil {
		return err
	}
	return SendMessageNearby(c.tx, c.rng, c.now, "kick_out_nearby", c.char, []int{c.char.ID, target.ID}, "", "", payload)
}
