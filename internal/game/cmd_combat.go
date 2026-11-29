// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"maps"
	"math"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// MoveCreature moves a wildlife creature one tile into an adjacent habitable tile
// (falling back to any adjacent existing tile if none are habitable). Immobile
// creatures (e.g. beehive) stay put.
//
// Coffee: commands/move_creature.coffee
func MoveCreature(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, creature *store.Character) error {
	ct := d.Creatures[creature.CreatureType]
	if ct == nil || ct.Immobile {
		return nil
	}
	tiles, err := tx.TilesInRect(creature.X-1, creature.X+1, creature.Y-1, creature.Y+1, creature.Z)
	if err != nil {
		return err
	}
	var adjacent []*store.Tile
	for _, t := range tiles {
		if t.X == creature.X && t.Y == creature.Y && t.Z == creature.Z {
			continue
		}
		adjacent = append(adjacent, t)
	}
	if len(adjacent) == 0 {
		return nil
	}

	var candidates []*store.Tile
	if len(ct.HabitatTags) > 0 {
		for _, t := range adjacent {
			if tr := d.Terrains[t.Terrain]; tr != nil && ct.IsHabitable(tr.Tags) {
				candidates = append(candidates, t)
			}
		}
	}
	if len(candidates) == 0 {
		candidates = adjacent
	}
	dest := candidates[rng.IntN(len(candidates))]
	return Teleport(tx, d, now, creature, dest.X, dest.Y, dest.Z)
}

// RemoveBuilding clears a tile's building and, if it has an interior, kicks
// all occupants back outside (z=0) and deletes the z=1 tile.
//
// Coffee: commands/remove_building.coffee
func RemoveBuilding(tx *store.Tx, d *data.Data, now time.Time, tile *store.Tile) error {
	if tile == nil || tile.Building == "" {
		return nil
	}
	b := d.Buildings[tile.Building]
	if err := tx.ClearTileBuilding(tile.X, tile.Y, tile.Z); err != nil {
		return err
	}
	tile.Building = ""
	tile.HP = 0
	tile.HQ = false
	tile.Writing = ""

	if b != nil && b.Interior != "" {
		inside, err := tx.CharactersAt(tile.X, tile.Y, 1)
		if err != nil {
			return err
		}
		for _, c := range inside {
			if err := Teleport(tx, d, now, c, tile.X, tile.Y, 0); err != nil {
				return err
			}
		}
		if err := tx.DeleteTile(tile.X, tile.Y, 1); err != nil {
			return err
		}
	}
	return nil
}

// DestroyBuilding notifies witnesses, removes the building (and interior), and
// disbands the settlement if the destroyed building was its HQ totem.
//
// Coffee: commands/destroy_building.coffee
func DestroyBuilding(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, destroyer *store.Character, tile *store.Tile) error {
	if tile == nil || tile.Building == "" {
		return nil
	}
	now = now.UTC()
	b := d.Buildings[tile.Building]
	if b == nil {
		return nil
	}
	wasHQ := tile.HQ
	settlementID := tile.SettlementID

	var settlement *store.Settlement
	if settlementID != 0 {
		s, err := tx.SettlementByID(settlementID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		settlement = s
	}

	sender := destroyer
	if sender == nil {
		sender = &store.Character{}
	}
	basePayload := MessagePayload{
		Building: b.ID,
	}
	if destroyer != nil {
		basePayload.DestroyerName = destroyer.Name
		basePayload.DestroyerSlug = destroyer.Slug
	}

	if err := SendMessageCoords(tx, rng, now, "destroyed_nearby", sender, tile.X, tile.Y, 0, nil, "", "", basePayload); err != nil {
		return err
	}
	if b.Interior != "" {
		if err := SendMessageCoords(tx, rng, now, "destroyed_inside", sender, tile.X, tile.Y, 1, nil, "", "", basePayload); err != nil {
			return err
		}
	}
	if settlement != nil && !wasHQ {
		if err := SendMessageSettlement(tx, rng, now, "destroyed_settlement_building", sender, settlement.ID, nil, "", "", basePayload); err != nil {
			return err
		}
	}
	if settlement != nil && wasHQ {
		broadcastPayload := basePayload
		broadcastPayload.SettlementID = settlement.ID
		broadcastPayload.SettlementName = settlement.Name
		broadcastPayload.SettlementSlug = settlement.Slug
		if err := BroadcastMessage(tx, rng, now, "settlement_removed", sender, nil, "", "", broadcastPayload); err != nil {
			return err
		}
	}

	if err := RemoveBuilding(tx, d, now, tile); err != nil {
		return err
	}
	if settlement != nil && wasHQ {
		destroyerID := 0
		if destroyer != nil {
			destroyerID = destroyer.ID
		}
		if err := tx.DestroySettlement(settlement.ID, destroyerID, now); err != nil {
			return err
		}
	}
	return nil
}

// Attack resolves a melee/weapon attack from attacker against target (player or creature).
//
// Coffee: commands/attack.coffee
func Attack(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, attacker, target *store.Character, tile *store.Tile, weapon *data.Item) error {
	now = now.UTC()
	skills, err := loadSkillSet(tx, attacker.ID)
	if err != nil {
		return err
	}
	hasSkill := func(s string) bool { return skills[s] }

	isCreature := target.IsCreature
	var creatureDef *data.Creature
	if isCreature {
		creatureDef = d.Creatures[target.CreatureType]
	}

	accuracy := weapon.Accuracy(hasSkill)
	hit := rng.Float64() <= accuracy
	broken := hit && weapon.BreakOdds > 0 && rng.Float64() <= weapon.BreakOdds

	dmg := 0
	if hit {
		dmg = weapon.Damage(hasSkill)
		if dmg > target.HP {
			dmg = target.HP
		}
	}
	kill := target.HP-dmg <= 0

	frags := 0
	if kill && !isCreature {
		frags = int(math.Ceil(float64(target.Frags) / 2.0))
	}

	removeFromSettlement := false
	var targetSettlement *store.Settlement
	if kill && !isCreature && target.SettlementProvisional && attacker.SettlementID != 0 && attacker.SettlementID == target.SettlementID {
		removeFromSettlement = true
		s, err := tx.SettlementByID(target.SettlementID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		targetSettlement = s
	}

	// Creature reaction if it survived.
	var respType string
	var respHit bool
	var respDmg int
	var respKill bool
	if !kill && creatureDef != nil && len(creatureDef.Reactions) > 0 {
		reaction := creatureDef.React(rng.Float64())
		switch reaction.Kind {
		case data.ReactionFlee:
			respType = "flee"
		case data.ReactionCounterAttack:
			respType = "attack"
			respHit = rng.Float64() <= reaction.Accuracy
			if respHit {
				respDmg = reaction.Damage
				if respDmg > attacker.HP {
					respDmg = attacker.HP
				}
				respKill = respDmg >= attacker.HP
			}
		}
	}

	// Creature loot on kill.
	var loot map[string]int
	if kill && creatureDef != nil {
		src := creatureDef.Loot
		if skills["butchering"] && len(creatureDef.ButcherLoot) > 0 {
			src = creatureDef.ButcherLoot
		}
		if len(src) > 0 {
			loot = maps.Clone(src)
		}
	}

	// --- Apply attacker updates ---
	if respHit && respDmg > 0 {
		if err := tx.UpdateCharacterHP(attacker.ID, attacker.HP, attacker.HP-respDmg, now); err != nil {
			return err
		}
		attacker.HP -= respDmg
	}
	if hit {
		xp := int(math.Ceil(float64(dmg+1) / 2.0))
		if kill {
			xp = dmg + 20
		}
		if err := tx.GiveXP(attacker.ID, "warrior", xp); err != nil {
			return err
		}
	}
	if kill && !isCreature {
		if err := tx.AddCharacterKillsAndFrags(attacker.ID, 1, frags); err != nil {
			return err
		}
	}
	if broken {
		if err := tx.RemoveCharacterItem(attacker.ID, weapon.ID, 1); err != nil {
			return err
		}
	}
	if len(loot) > 0 {
		if err := Give(tx, d, attacker, nil, GiveSpec{Items: loot}); err != nil {
			return err
		}
	}

	// --- Apply target updates ---
	if kill && isCreature {
		if err := tx.DeleteCharacter(target.ID); err != nil {
			return err
		}
	} else {
		if hit {
			if err := tx.UpdateCharacterHP(target.ID, target.HP, target.HP-dmg, now); err != nil {
				return err
			}
			target.HP -= dmg
		}
		if kill && !isCreature {
			if err := tx.AddCharacterKillsAndFrags(target.ID, 0, -frags); err != nil {
				return err
			}
		}
		if removeFromSettlement && targetSettlement != nil {
			if err := tx.LeaveSettlement(targetSettlement.ID, target.ID); err != nil {
				return err
			}
		}
		if respType == "flee" {
			if err := MoveCreature(tx, d, now, rng, target); err != nil {
				return err
			}
		}
	}

	// --- Notifications ---
	payload := MessagePayload{
		Weapon:         weapon.ID,
		Broken:         BrokenField{Flag: broken},
		TargetID:       target.ID,
		TargetCreature: target.CreatureType,
		TargetName:     target.Name,
		TargetSlug:     target.Slug,
		Loot:           loot,
	}
	if hit {
		payload.Damage = dmg
		payload.Kill = kill
		payload.Frags = frags
	}
	if removeFromSettlement && targetSettlement != nil {
		payload.KickedFromSettlement = true
		payload.SettlementID = targetSettlement.ID
		payload.SettlementName = targetSettlement.Name
		payload.SettlementSlug = targetSettlement.Slug
	}
	switch respType {
	case "flee":
		payload.Response = "flee"
	case "attack":
		if respHit {
			payload.Response = "hit"
			payload.ResponseDamage = respDmg
			payload.ResponseKill = respKill
		} else {
			payload.Response = "miss"
		}
	}

	if err := SendMessage(tx, rng, now, "attack", attacker, attacker.ID, "", "", payload); err != nil {
		return err
	}
	if !isCreature {
		if err := SendMessage(tx, rng, now, "attacked", attacker, target.ID, "", "", payload); err != nil {
			return err
		}
	}
	if err := SendMessageNearby(tx, rng, now, "attack_nearby", attacker, []int{attacker.ID, target.ID}, "", "", payload); err != nil {
		return err
	}
	if removeFromSettlement && targetSettlement != nil {
		if err := SendMessageSettlement(tx, rng, now, "kicked_from_settlement", attacker, targetSettlement.ID, nil, "", "", payload); err != nil {
			return err
		}
	}
	return nil
}

// DamageBuilding resolves a weapon attack against the building on tile.
//
// Coffee: commands/damage_building.coffee
func DamageBuilding(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, attacker *store.Character, tile *store.Tile, weapon *data.Item) error {
	now = now.UTC()
	b := d.Buildings[tile.Building]
	if b == nil {
		return userError("Invalid Action")
	}
	if b.Invulnerable {
		return userError("That building cannot be damaged.")
	}

	skills, err := loadSkillSet(tx, attacker.ID)
	if err != nil {
		return err
	}
	hasSkill := func(s string) bool { return skills[s] }

	accuracy := weapon.Accuracy(hasSkill)
	hit := rng.Float64() <= accuracy
	broken := hit && weapon.BreakOdds > 0 && rng.Float64() <= weapon.BreakOdds
	dmg := weapon.Damage(hasSkill)
	if dmg > tile.HP {
		dmg = tile.HP
	}
	destroyed := hit && dmg >= tile.HP

	var settlement *store.Settlement
	if tile.SettlementID != 0 {
		s, err := tx.SettlementByID(tile.SettlementID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		settlement = s
	}

	payload := MessagePayload{
		Building: b.ID,
		Weapon:   weapon.ID,
		Broken:   BrokenField{Flag: broken},
	}
	if settlement != nil {
		payload.SettlementID = settlement.ID
		payload.SettlementName = settlement.Name
		payload.SettlementSlug = settlement.Slug
	}
	if hit {
		payload.Hit = true
		payload.Damage = dmg
		payload.Destroyed = destroyed
	}

	// Send damage notifications before DestroyBuilding removes interior/settlement.
	if err := SendMessage(tx, rng, now, "damage_building", attacker, attacker.ID, "", "", payload); err != nil {
		return err
	}
	if err := SendMessageNearby(tx, rng, now, "damage_building_nearby", attacker, []int{attacker.ID}, "", "", payload); err != nil {
		return err
	}
	if b.Interior != "" {
		if err := SendMessageCoords(tx, rng, now, "damage_building_inside", attacker, tile.X, tile.Y, 1, nil, "", "", payload); err != nil {
			return err
		}
	}
	if settlement != nil {
		tileChars, err := tx.CharactersAt(tile.X, tile.Y, tile.Z)
		if err != nil {
			return err
		}
		blacklist := make([]int, 0, len(tileChars))
		for _, c := range tileChars {
			if !c.IsCreature {
				blacklist = append(blacklist, c.ID)
			}
		}
		if err := SendMessageSettlement(tx, rng, now, "damage_settlement_building", attacker, settlement.ID, blacklist, "", "", payload); err != nil {
			return err
		}
	}

	if hit {
		xp := int(math.Ceil(float64(dmg+1) / 2.0))
		if destroyed {
			xp = dmg + 20
		}
		if err := tx.GiveXP(attacker.ID, "warrior", xp); err != nil {
			return err
		}
	}
	if broken {
		if err := tx.RemoveCharacterItem(attacker.ID, weapon.ID, 1); err != nil {
			return err
		}
	}
	if hit {
		if destroyed {
			if err := DestroyBuilding(tx, d, now, rng, attacker, tile); err != nil {
				return err
			}
		} else {
			if err := tx.UpdateTileHP(tile.X, tile.Y, tile.Z, -dmg, b.MaxHP()); err != nil {
				return err
			}
			tile.HP -= dmg
		}
	}
	return nil
}
