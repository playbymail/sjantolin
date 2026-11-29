// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"encoding/json"
	"fmt"
)

// MessageGives represents the `gives` sub-object stored in craft/repair message payloads.
type MessageGives struct {
	Items  map[string]int `json:"items,omitempty"`
	TileHP int            `json:"tile_hp,omitempty"`
}

// BrokenField decodes the `broken` payload field, which is a bool in some events
// (attack, chop, dig, quarry, damage_building) and a []string of item IDs in
// others (built, craft, repair).
type BrokenField struct {
	Flag  bool
	Items []string
}

// UnmarshalJSON accepts either a JSON boolean or a JSON array of item ID strings.
func (b *BrokenField) UnmarshalJSON(raw []byte) error {
	var flag bool
	if err := json.Unmarshal(raw, &flag); err == nil {
		b.Flag = flag
		b.Items = nil
		return nil
	}
	var items []string
	if err := json.Unmarshal(raw, &items); err == nil {
		b.Items = items
		b.Flag = len(items) > 0
		return nil
	}
	return fmt.Errorf("invalid broken field: %s", string(raw))
}

// MarshalJSON encodes Items when present, otherwise Flag (omitting false via omitempty when needed).
func (b BrokenField) MarshalJSON() ([]byte, error) {
	if len(b.Items) > 0 {
		return json.Marshal(b.Items)
	}
	return json.Marshal(b.Flag)
}

// MessagePayload holds the typed JSON metadata stored in chat_messages.payload_json
// for all 75 game event and social chat templates.
//
// Coffee: apps/game/views/game/chat/*.pug
type MessagePayload struct {
	TargetID       int    `json:"target_id,omitempty"`
	TargetName     string `json:"target_name,omitempty"`
	TargetSlug     string `json:"target_slug,omitempty"`
	TargetCreature string `json:"target_creature,omitempty"`

	SettlementID   int    `json:"settlement_id,omitempty"`
	SettlementSlug string `json:"settlement_slug,omitempty"`
	SettlementName string `json:"settlement_name,omitempty"`
	Leader         bool   `json:"leader,omitempty"`
	Slug           string `json:"slug,omitempty"`
	Name           string `json:"name,omitempty"`

	DestroyerSlug string `json:"destroyer_slug,omitempty"`
	DestroyerName string `json:"destroyer_name,omitempty"`

	WinnerSlug  string `json:"winner_slug,omitempty"`
	WinnerName  string `json:"winner_name,omitempty"`
	LoserSlug   string `json:"loser_slug,omitempty"`
	LoserName   string `json:"loser_name,omitempty"`
	LeaderTitle string `json:"leader_title,omitempty"`

	VotingForID   int    `json:"voting_for_id,omitempty"`
	VotingForSlug string `json:"voting_for_slug,omitempty"`
	VotingForName string `json:"voting_for_name,omitempty"`

	Weapon               string         `json:"weapon,omitempty"`
	Damage               int            `json:"damage,omitempty"`
	Hit                  bool           `json:"hit,omitempty"`
	Kill                 bool           `json:"kill,omitempty"`
	Frags                int            `json:"frags,omitempty"`
	KickedFromSettlement bool           `json:"kicked_from_settlement,omitempty"`
	Broken               BrokenField    `json:"broken,omitempty"`
	BrokenItem           string         `json:"broken_item,omitempty"`
	Response             string         `json:"response,omitempty"`
	ResponseDamage       int            `json:"response_damage,omitempty"`
	ResponseKill         bool           `json:"response_kill,omitempty"`
	Loot                 map[string]int `json:"loot,omitempty"`

	Food      string `json:"food,omitempty"`
	Building  string `json:"building,omitempty"`
	Destroyed bool   `json:"destroyed,omitempty"`
	Tool      string `json:"tool,omitempty"`
	Found     string `json:"found,omitempty"`
	Item      string `json:"item,omitempty"`
	Quantity  int    `json:"quantity,omitempty"`
	Count     int    `json:"count,omitempty"`
	Amount    int    `json:"amount,omitempty"`
	Remaining int    `json:"remaining,omitempty"`
	HPLost    int    `json:"hp_lost,omitempty"`
	HPMaxLost int    `json:"hp_max_lost,omitempty"`
	SkillName string `json:"skill_name,omitempty"`
	Success   bool   `json:"success,omitempty"`
	Favor     int    `json:"favor,omitempty"`

	Unsearchable bool     `json:"unsearchable,omitempty"`
	Abandoned    bool     `json:"abandoned,omitempty"`
	TotalOdds    *float64 `json:"total_odds,omitempty"`

	Outside bool          `json:"outside,omitempty"`
	Message string        `json:"message,omitempty"`
	Gives   *MessageGives `json:"gives,omitempty"`
	Shrank  bool          `json:"shrank,omitempty"`
}

// DecodeMessagePayload parses a chat_messages.payload_json column into MessagePayload.
// Empty or "{}" JSON yields a zero-value MessagePayload with nil error.
func DecodeMessagePayload(raw string) (MessagePayload, error) {
	var p MessagePayload
	if raw == "" || raw == "{}" {
		return p, nil
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return p, err
	}
	return p, nil
}

// EncodeMessagePayload serializes p to JSON for chat_messages.payload_json.
func EncodeMessagePayload(p MessagePayload) (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
