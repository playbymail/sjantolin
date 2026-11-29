// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"math"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

const (
	foodMaxHPMax  = 50
	foodMaxHunger = 3
)

// UseItem dispatches usable item behavior (food, heal, revive, ocarina).
//
// Coffee: commands/use.coffee
// Coffee: commands/use/food.coffee
// Coffee: commands/use/heal.coffee
// Coffee: commands/use/revive.coffee
// Coffee: commands/use/ocarina.coffee
func UseItem(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, user, target *store.Character, item *data.Item, tile *store.Tile) error {
	now = now.UTC()
	for _, tag := range item.Tags {
		switch tag {
		case "food":
			if err := useFood(tx, now, rng, user, target, item); err != nil {
				return err
			}
		case "heal":
			if err := useHeal(tx, now, rng, user, target, item, tile); err != nil {
				return err
			}
		case "revive":
			if err := useRevive(tx, now, rng, user, target, item, tile); err != nil {
				return err
			}
		case "ocarina":
			if err := useOcarina(tx, now, rng, user, target); err != nil {
				return err
			}
		}
	}
	return nil
}

func useFood(tx *store.Tx, now time.Time, rng *Rand, user, target *store.Character, item *data.Item) error {
	if target.Hunger >= foodMaxHunger {
		return userError("Your target is already full.")
	}
	hpMaxGain := 3
	if target.HPMax >= foodMaxHPMax {
		hpMaxGain = 0
	} else if target.HPMax+hpMaxGain > foodMaxHPMax {
		hpMaxGain = foodMaxHPMax - target.HPMax
	}

	if err := tx.RemoveCharacterItem(user.ID, item.ID, 1); err != nil {
		return err
	}
	if err := tx.UpdateCharacterFood(target.ID, target.HPMax+hpMaxGain, target.Hunger+1); err != nil {
		return err
	}
	target.HPMax += hpMaxGain
	target.Hunger++

	if err := SendMessage(tx, rng, now, "feed", user, user.ID, "", "", MessagePayload{
		Item:       item.ID,
		TargetID:   target.ID,
		TargetName: target.Name,
		TargetSlug: target.Slug,
	}); err != nil {
		return err
	}
	if user.ID != target.ID {
		if err := SendMessage(tx, rng, now, "fed", user, target.ID, "", "", MessagePayload{
			Item: item.ID,
		}); err != nil {
			return err
		}
	}
	return nil
}

func useHeal(tx *store.Tx, now time.Time, rng *Rand, healer, target *store.Character, item *data.Item, tile *store.Tile) error {
	if target.HP >= target.HPMax {
		if target.ID == healer.ID {
			return userError("You are already at full health.")
		}
		return userError("Your target is already at full health.")
	}
	if target.HP <= 0 {
		return userError("You cannot heal a dazed target without reviving them first.")
	}

	skills, err := loadSkillSet(tx, healer.ID)
	if err != nil {
		return err
	}
	inHospital := tile != nil && tile.Z != 0 && tile.Building == "hospital"
	amount := item.HealAmount(false, inHospital, func(s string) bool { return skills[s] })
	if amount <= 0 {
		amount = 5
	}
	maxHeal := target.HPMax - target.HP
	if amount > maxHeal {
		amount = maxHeal
	}
	remaining := maxHeal - amount

	if err := tx.RemoveCharacterItem(healer.ID, item.ID, 1); err != nil {
		return err
	}
	if err := tx.SetCharacterHP(target.ID, target.HP+amount, nil); err != nil {
		return err
	}
	target.HP += amount

	xp := int(math.Round(float64(amount)/2.0)) + 1
	if err := tx.GiveXP(healer.ID, "herbalist", xp); err != nil {
		return err
	}

	payload := MessagePayload{
		Item:       item.ID,
		Amount:     amount,
		Remaining:  remaining,
		TargetID:   target.ID,
		TargetName: target.Name,
		TargetSlug: target.Slug,
	}
	if err := SendMessage(tx, rng, now, "heal", healer, healer.ID, "", "", payload); err != nil {
		return err
	}
	if healer.ID != target.ID {
		if err := SendMessage(tx, rng, now, "healed", healer, target.ID, "", "", MessagePayload{
			Item:      item.ID,
			Amount:    amount,
			Remaining: remaining,
		}); err != nil {
			return err
		}
	}
	return SendMessageNearby(tx, rng, now, "heal_nearby", healer, []int{healer.ID, target.ID}, "", "", payload)
}

func useRevive(tx *store.Tx, now time.Time, rng *Rand, healer, target *store.Character, item *data.Item, tile *store.Tile) error {
	if healer.ID == target.ID {
		return userError("You cannot revive yourself.")
	}
	if target.HP > 0 {
		return userError("Your target is not dazed.")
	}
	if target.RevivableHP != nil {
		return userError("Your target is already recovering.")
	}

	skills, err := loadSkillSet(tx, healer.ID)
	if err != nil {
		return err
	}
	inHospital := tile != nil && tile.Z != 0 && tile.Building == "hospital"
	amount := item.HealAmount(true, inHospital, func(s string) bool { return skills[s] })
	if amount <= 0 {
		amount = 10
	}

	if err := tx.RemoveCharacterItem(healer.ID, item.ID, 1); err != nil {
		return err
	}
	if err := tx.IncrementCharacterRevives(healer.ID); err != nil {
		return err
	}
	if err := tx.SetCharacterRevivable(target.ID, amount); err != nil {
		return err
	}
	xp := int(math.Round(float64(amount)/2.0)) + 1
	if err := tx.GiveXP(healer.ID, "herbalist", xp); err != nil {
		return err
	}

	payload := MessagePayload{
		Item:       item.ID,
		Amount:     amount,
		TargetID:   target.ID,
		TargetName: target.Name,
		TargetSlug: target.Slug,
	}
	if err := SendMessage(tx, rng, now, "revive", healer, healer.ID, "", "", payload); err != nil {
		return err
	}
	if err := SendMessage(tx, rng, now, "revived", healer, target.ID, "", "", MessagePayload{
		Item:   item.ID,
		Amount: amount,
	}); err != nil {
		return err
	}
	return SendMessageNearby(tx, rng, now, "revive_nearby", healer, []int{healer.ID, target.ID}, "", "", payload)
}

func useOcarina(tx *store.Tx, now time.Time, rng *Rand, user, target *store.Character) error {
	var payload MessagePayload
	if user.ID != target.ID {
		payload.TargetID = target.ID
		payload.TargetName = target.Name
		payload.TargetSlug = target.Slug
	}
	if err := SendMessage(tx, rng, now, "ocarina", user, user.ID, "", "", payload); err != nil {
		return err
	}
	return SendMessageNearby(tx, rng, now, "ocarina_nearby", user, []int{user.ID}, "", "", payload)
}
