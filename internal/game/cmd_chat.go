// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

const (
	// ChatPageSize is the number of messages per page on /game/chat.
	ChatPageSize = 25
	// ShoutRadius is the circle radius (in tiles) reached by /shout.
	ShoutRadius = 15
)

var (
	chatCommandRe = regexp.MustCompile(`^(?:/(\w+)\s)?(.+)$`)
	chatWhisperRe = regexp.MustCompile(`^@(\w+)\s(.+)$`)
)

var chatVolumeShortcuts = map[string]string{
	"w":    "whisper",
	"t":    "whisper",
	"tell": "whisper",
	"me":   "emote",
	"g":    "settlement",
}

// ChatPageView holds the state needed to render GET /game/chat.
//
// Coffee: apps/game/routes/chat.coffee
type ChatPageView struct {
	Character           *store.Character
	CharacterSettlement *store.Settlement
	HasTriage           bool
	Page                int
	PageSize            int
	Messages            []GameMessage
}

// LoadChatPage loads one page of chat/event messages for charID.
//
// Coffee: apps/game/routes/chat.coffee
// Coffee: queries/latest_chat_messages.coffee
func LoadChatPage(tx *store.Tx, charID, page, pageSize int) (*ChatPageView, error) {
	if page < 1 {
		return nil, userError("Invalid Page")
	}
	if pageSize <= 0 {
		pageSize = ChatPageSize
	}
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return nil, err
	}
	var settlement *store.Settlement
	if char.SettlementID != 0 {
		s, err := tx.SettlementByID(char.SettlementID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		settlement = s
	}
	skills, err := loadSkillSet(tx, char.ID)
	if err != nil {
		return nil, err
	}
	rawMsgs, err := tx.MessagesForRecipient(char.ID, (page-1)*pageSize, pageSize)
	if err != nil {
		return nil, err
	}
	msgs := make([]GameMessage, len(rawMsgs))
	for i, m := range rawMsgs {
		payload, err := DecodeMessagePayload(m.PayloadJSON)
		if err != nil {
			payload = MessagePayload{}
		}
		msgs[i] = GameMessage{Raw: m, Payload: payload}
	}
	return &ChatPageView{
		Character:           char,
		CharacterSettlement: settlement,
		HasTriage:           skills["triage"],
		Page:                page,
		PageSize:            pageSize,
		Messages:            msgs,
	}, nil
}

// ParseAndSendChat parses a chat command string (/say, /shout, /whisper, /emote,
// /ooc, /settlement, and shortcuts /w, /t, /tell, /me, /g) and delivers it.
//
// Coffee: apps/game/routes/chat.coffee
// Coffee: commands/say.coffee
func ParseAndSendChat(tx *store.Tx, now time.Time, rng *Rand, charID int, rawText string) error {
	now = now.UTC()
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return err
	}

	if tooLong(rawText, MaxChatLength) {
		return userError("Message too long.")
	}

	m := chatCommandRe.FindStringSubmatch(rawText)
	if m == nil {
		return nil
	}
	volume := strings.ToLower(m[1])
	text := m[2]
	if volume == "" {
		volume = "say"
	}
	if mapped, ok := chatVolumeShortcuts[volume]; ok {
		volume = mapped
	}

	if volume == "settlement" && char.SettlementID == 0 {
		return userError("You are not a member of a settlement.")
	}

	var target *store.Character
	if volume == "whisper" {
		wm := chatWhisperRe.FindStringSubmatch(text)
		if wm == nil || wm[1] == "" {
			return userError("Invalid Whisper")
		}
		targetName := wm[1]
		text = wm[2]
		t, err := tx.CharacterByName(targetName)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return userError("No such player.")
			}
			return err
		}
		target = t
	}

	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	return Say(tx, now, rng, char, target, text, volume)
}

// Say delivers a social chat message with the given volume.
//
// Coffee: commands/say.coffee
func Say(tx *store.Tx, now time.Time, rng *Rand, char *store.Character, target *store.Character, text, volume string) error {
	now = now.UTC()
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if tooLong(text, MaxChatLength) {
		return userError("Message too long.")
	}

	switch volume {
	case "whisper":
		if target == nil {
			return nil
		}
		payload := MessagePayload{
			TargetID:   target.ID,
			TargetName: target.Name,
			TargetSlug: target.Slug,
		}
		return SendMessageAll(tx, rng, now, "social", char, []int{char.ID, target.ID}, nil, "whisper", text, payload)

	case "shout":
		circle := CoordsInCircleAround(Coord{X: char.X, Y: char.Y}, ShoutRadius)
		inCircle := make(map[Coord]bool, len(circle))
		for _, pt := range circle {
			inCircle[pt] = true
		}
		var recipients []int
		for _, z := range []int{0, 1} {
			chars, err := tx.CharactersInRect(char.X-ShoutRadius, char.X+ShoutRadius, char.Y-ShoutRadius, char.Y+ShoutRadius, z)
			if err != nil {
				return err
			}
			for _, c := range chars {
				if !c.IsCreature && inCircle[Coord{X: c.X, Y: c.Y}] {
					recipients = append(recipients, c.ID)
				}
			}
		}
		return SendMessageAll(tx, rng, now, "social", char, recipients, nil, "shout", text, MessagePayload{})

	case "ooc":
		players, err := tx.ActivePlayers(ActivePlayerCutoff(now))
		if err != nil {
			return err
		}
		recipients := make([]int, len(players))
		for i, p := range players {
			recipients[i] = p.ID
		}
		return SendMessageAll(tx, rng, now, "social", char, recipients, nil, "ooc", text, MessagePayload{})

	case "settlement":
		if char.SettlementID == 0 {
			return userError("You are not in a settlement.")
		}
		return SendMessageSettlement(tx, rng, now, "social", char, char.SettlementID, nil, "settlement", text, MessagePayload{})

	case "say", "emote":
		return SendMessageNearby(tx, rng, now, "social", char, nil, volume, text, MessagePayload{})

	default:
		return userError("Unknown Chat Volume")
	}
}
