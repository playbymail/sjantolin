// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// UserError represents a player-facing game rule rejection (e.g. "Insufficient AP").
// HTTP handlers redirect with ?error=<msg> instead of returning 500.
type UserError struct {
	Msg string
}

func (e *UserError) Error() string { return e.Msg }

func userError(msg string) error {
	return &UserError{Msg: msg}
}

func userErrorf(format string, args ...any) error {
	return &UserError{Msg: fmt.Sprintf(format, args...)}
}

// AsUserError extracts the player-facing message if err is or wraps a *UserError.
func AsUserError(err error) (string, bool) {
	var ue *UserError
	if errors.As(err, &ue) {
		return ue.Msg, true
	}
	return "", false
}

// ActionResult carries optional post-action instructions for HTTP handlers.
type ActionResult struct {
	// Redirect overrides the default "/game" redirect when non-empty (e.g. "/game/settle").
	Redirect string
}

// ActionParams carries the form values submitted to POST /game/actions/{action_key}.
type ActionParams struct {
	Item     string
	TargetID int
	Quantity int
	Count    int
	Recipe   string
	Building string
	Message  string

	// Admit, if not nil, is called after the action is found available, the
	// character is allowed to act (not dazed, or the action allows it), and
	// has enough AP, immediately before the action runs. A non-nil error
	// refuses the action and is returned by ExecuteAction. HTTP handlers use
	// it to record per-character cooldowns only for requests that pass those
	// checks, as apps/game/routes/actions.coffee did.
	Admit func() error
}

// ChargeAP subtracts ap from char's AP balance and updates last_action.
//
// Coffee: commands/charge_ap.coffee
func ChargeAP(tx *store.Tx, char *store.Character, ap float64, now time.Time) error {
	if ap < 0 {
		return userError("Invalid AP Quantity")
	}
	apMilli := int(math.Round(ap * 1000.0))
	if apMilli > char.APMilli {
		return userError("Insufficient AP")
	}
	now = now.UTC()
	if err := tx.ChangeAP(char.ID, -apMilli, 0, int(data.MaxAP*1000), &now); err != nil {
		return err
	}
	char.APMilli -= apMilli
	if char.APMilli < 0 {
		char.APMilli = 0
	}
	char.LastAction = now
	return nil
}

// defaultTerrainForZ returns the synthetic terrain ID used when a tile does not exist in tiles.
func defaultTerrainForZ(z int) string {
	if z != 0 {
		return "nothing"
	}
	return data.DefaultTerrain
}

// loadTileOrSynthetic loads tile (x, y, z) from tx or returns an unsaved default tile.
func loadTileOrSynthetic(tx *store.Tx, x, y, z int) (*store.Tile, error) {
	t, err := tx.TileAt(x, y, z)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return &store.Tile{
				X:       x,
				Y:       y,
				Z:       z,
				Terrain: defaultTerrainForZ(z),
			}, nil
		}
		return nil, err
	}
	return t, nil
}

// loadSkillSet loads a character's skills into a map.
func loadSkillSet(tx *store.Tx, charID int) (map[string]bool, error) {
	list, err := tx.CharacterSkills(charID)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(list))
	for _, s := range list {
		set[s] = true
	}
	return set, nil
}

// loadItemMap loads a character's inventory into a map of itemID -> count.
func loadItemMap(tx *store.Tx, charID int) (map[string]int, []store.ItemStack, error) {
	stacks, err := tx.CharacterItems(charID)
	if err != nil {
		return nil, nil, err
	}
	m := make(map[string]int, len(stacks))
	for _, st := range stacks {
		m[st.ItemID] = st.Count
	}
	return m, stacks, nil
}

// visibleOccupantCount returns the number of active-or-healthy players on (x, y, z),
// including includeCharID if it is a visible player (even before its row is updated).
func visibleOccupantCount(tx *store.Tx, x, y, z int, cutoff time.Time, movingChar *store.Character) (int, error) {
	chars, err := tx.CharactersAt(x, y, z)
	if err != nil {
		return 0, err
	}
	count := 0
	foundMoving := false
	for _, c := range chars {
		if movingChar != nil && c.ID == movingChar.ID {
			foundMoving = true
		}
		if IsVisiblePlayer(c, cutoff) {
			count++
		}
	}
	if movingChar != nil && !foundMoving && IsVisiblePlayer(movingChar, cutoff) {
		count++
	}
	return count, nil
}

// Teleport moves char to (toX, toY, toZ), ensuring the destination tile exists
// and recalculating the character's hourly AP recovery rate.
//
// Coffee: commands/teleport.coffee
func Teleport(tx *store.Tx, d *data.Data, now time.Time, char *store.Character, toX, toY, toZ int) error {
	now = now.UTC()
	toTile, err := tx.EnsureTile(toX, toY, toZ, defaultTerrainForZ(toZ))
	if err != nil {
		return err
	}
	skills, err := loadSkillSet(tx, char.ID)
	if err != nil {
		return err
	}
	cutoff := ActivePlayerCutoff(now)
	occupants, err := visibleOccupantCount(tx, toX, toY, toZ, cutoff, char)
	if err != nil {
		return err
	}
	recovery := CalculateRecovery(d, char, skills, toTile, occupants)
	recoveryMilli := int(math.Round(recovery * 1000.0))

	if err := tx.UpdateCharacterPosAndRecovery(char.ID, toX, toY, toZ, recoveryMilli); err != nil {
		return err
	}
	char.X = toX
	char.Y = toY
	char.Z = toZ
	char.RecoveryMilli = recoveryMilli
	return nil
}
