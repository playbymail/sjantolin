// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"slices"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

// SendMessage sends a single game/chat message to recipientID.
//
// Coffee: commands/send_message.coffee
func SendMessage(tx *store.Tx, rng *Rand, now time.Time, msgType string, sender *store.Character, recipientID int, volume, text string, payload MessagePayload) error {
	return SendMessageAll(tx, rng, now, msgType, sender, []int{recipientID}, nil, volume, text, payload)
}

// SendMessageAll sends a shared-tx message to every player ID in recipientIDs
// not listed in blacklistIDs. Creatures are never sent messages. A nil sender
// sends an environmental/system message with an empty sender.
//
// Coffee: commands/send_message_all.coffee
func SendMessageAll(tx *store.Tx, rng *Rand, now time.Time, msgType string, sender *store.Character, recipientIDs []int, blacklistIDs []int, volume, text string, payload MessagePayload) error {
	if len(recipientIDs) == 0 {
		return nil
	}
	var senderID int
	var senderName, senderSlug string
	if sender != nil {
		senderID = sender.ID
		senderName = sender.Name
		senderSlug = sender.Slug
	}
	payloadJSON, err := EncodeMessagePayload(payload)
	if err != nil {
		return err
	}
	now = now.UTC()
	txID := newMessageTx(rng, now)
	seen := make(map[int]bool, len(recipientIDs))
	for _, rid := range recipientIDs {
		if rid == 0 || seen[rid] || slices.Contains(blacklistIDs, rid) {
			continue
		}
		seen[rid] = true
		if _, err := tx.InsertMessage(store.ChatMessage{
			Tx:          txID,
			Type:        msgType,
			SenderID:    senderID,
			SenderName:  senderName,
			SenderSlug:  senderSlug,
			RecipientID: rid,
			Volume:      volume,
			Text:        text,
			Sent:        now,
			PayloadJSON: payloadJSON,
		}); err != nil {
			return err
		}
	}
	return nil
}

// SendMessageCoords sends a message to all non-creature players standing on (x, y, z)
// excluding blacklistIDs.
//
// Coffee: commands/send_message_coords.coffee
func SendMessageCoords(tx *store.Tx, rng *Rand, now time.Time, msgType string, sender *store.Character, x, y, z int, blacklistIDs []int, volume, text string, payload MessagePayload) error {
	chars, err := tx.CharactersAt(x, y, z)
	if err != nil {
		return err
	}
	var recipients []int
	for _, c := range chars {
		if !c.IsCreature {
			recipients = append(recipients, c.ID)
		}
	}
	return SendMessageAll(tx, rng, now, msgType, sender, recipients, blacklistIDs, volume, text, payload)
}

// SendMessageNearby sends a message to all non-creature players on sender's tile
// excluding blacklistIDs.
//
// Coffee: commands/send_message_nearby.coffee
func SendMessageNearby(tx *store.Tx, rng *Rand, now time.Time, msgType string, sender *store.Character, blacklistIDs []int, volume, text string, payload MessagePayload) error {
	if sender == nil {
		return nil
	}
	return SendMessageCoords(tx, rng, now, msgType, sender, sender.X, sender.Y, sender.Z, blacklistIDs, volume, text, payload)
}

// SendMessageSettlement sends a message to all members of settlementID
// excluding blacklistIDs, populating SettlementID/Name/Slug on payload.
//
// Coffee: commands/send_message_settlement.coffee
func SendMessageSettlement(tx *store.Tx, rng *Rand, now time.Time, msgType string, sender *store.Character, settlementID int, blacklistIDs []int, volume, text string, payload MessagePayload) error {
	s, err := tx.SettlementByID(settlementID)
	if err != nil {
		return err
	}
	members, err := tx.SettlementMembers(settlementID)
	if err != nil {
		return err
	}
	payload.SettlementID = s.ID
	payload.SettlementName = s.Name
	payload.SettlementSlug = s.Slug
	recipients := make([]int, len(members))
	for i, m := range members {
		recipients[i] = m.CharacterID
	}
	return SendMessageAll(tx, rng, now, msgType, sender, recipients, blacklistIDs, volume, text, payload)
}

// BroadcastMessage sends a message to every player character in the world
// excluding blacklistIDs.
//
// Coffee: commands/broadcast_message.coffee
func BroadcastMessage(tx *store.Tx, rng *Rand, now time.Time, msgType string, sender *store.Character, blacklistIDs []int, volume, text string, payload MessagePayload) error {
	players, err := tx.AllPlayers()
	if err != nil {
		return err
	}
	recipients := make([]int, len(players))
	for i, p := range players {
		recipients[i] = p.ID
	}
	return SendMessageAll(tx, rng, now, msgType, sender, recipients, blacklistIDs, volume, text, payload)
}
