// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/cerrs"
	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// Sentinel errors returned by Authorize and Register.
// Their messages match the ?msg= query codes used on the home and login pages.
const (
	ErrBadCredentials      = cerrs.Error("bad_pw")
	ErrEmailTaken          = cerrs.Error("email_taken")
	ErrNameTaken           = cerrs.Error("name_taken")
	ErrTooShort            = cerrs.Error("too_short")
	ErrTooLong             = cerrs.Error("too_long")
	ErrInvalidName         = cerrs.Error("invalid_name")
	ErrInvalidEmail        = cerrs.Error("no_email")
	ErrPasswordMismatch    = cerrs.Error("pw_not_match")
	ErrSettlementDestroyed = cerrs.Error("settlement_destroyed")
	ErrSettlementClosed    = cerrs.Error("settlement_closed")
	ErrNoSpawnTile         = cerrs.Error("no_spawn_tile")
)

const (
	maxRandomSpawnAttempts = 100
	activePlayerWindow     = 5 * 24 * time.Hour
)

var (
	// Matches JavaScript /^\w+$/ on ASCII usernames.
	validUsernameRe = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	// Matches JavaScript /^.+@.+\..+$/ while rejecting whitespace.
	validEmailRe = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
)

// ActivePlayerCutoff returns the timestamp threshold (5 days before now) used
// to count active players and filter newest players.
//
// Coffee: queries/count_active_characters.coffee, queries/rankings/younguns.coffee
func ActivePlayerCutoff(now time.Time) time.Time {
	return now.UTC().Add(-activePlayerWindow)
}

// Authorize verifies an email and password against the stored bcrypt hash.
//
// Coffee: queries/authorize.coffee
func Authorize(tx *store.Tx, email, password string) (*store.Character, error) {
	email = strings.TrimSpace(email)
	if email == "" || password == "" {
		return nil, ErrBadCredentials
	}
	c, err := tx.CharacterByEmail(email)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrBadCredentials
		}
		return nil, err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(c.PasswordHash), []byte(password)); err != nil {
		return nil, ErrBadCredentials
	}
	return c, nil
}

// IsSpawnableTile reports whether a new wandering character may spawn on tile.
//
// Coffee: queries/get_random_spawnable_tile.coffee
func IsSpawnableTile(d *data.Data, tile *store.Tile) bool {
	if tile == nil {
		return false
	}
	terrainID := tile.Terrain
	if terrainID == "" {
		terrainID = data.DefaultTerrain
	}
	terrain, ok := d.Terrains[terrainID]
	if !ok || terrain.BlockSpawning {
		return false
	}
	if tile.Region != "" {
		if region, ok := d.Regions[tile.Region]; ok && region.BlockSpawning {
			return false
		}
	}
	return true
}

// RandomSpawnableTile picks a random exterior non-default tile that allows spawning.
//
// Coffee: queries/get_random_spawnable_tile.coffee
// Coffee: queries/get_random_tile.coffee
func RandomSpawnableTile(tx *store.Tx, d *data.Data, rng *Rand) (*store.Tile, error) {
	count, err := tx.CountNonDefaultTiles(data.DefaultTerrain)
	if err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, ErrNoSpawnTile
	}
	for range maxRandomSpawnAttempts {
		offset := rng.IntN(count)
		tile, err := tx.NonDefaultTileAtOffset(data.DefaultTerrain, offset)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			return nil, err
		}
		if IsSpawnableTile(d, tile) {
			return tile, nil
		}
	}
	return nil, ErrNoSpawnTile
}

// RegisterRequest holds the inputs submitted to register a new player account.
type RegisterRequest struct {
	Username     string
	Email        string
	Password     string
	Password2    string
	SettlementID int
	BcryptCost   int // 0 uses bcrypt.DefaultCost
}

// Register validates a new player registration, creates the character with
// starting items, optionally joins the chosen open settlement, and returns the
// created character.
//
// Coffee: apps/website/routes/register.coffee
// Coffee: commands/create_character.coffee
// Coffee: commands/hash_password.coffee
// Coffee: commands/join_settlement.coffee
func Register(tx *store.Tx, d *data.Data, rng *Rand, now time.Time, req RegisterRequest) (*store.Character, error) {
	now = now.UTC()
	name := req.Username
	email := strings.TrimSpace(req.Email)

	// Uniqueness checks matching register.coffee order.
	if email != "" {
		if _, err := tx.CharacterByEmail(email); err == nil {
			return nil, ErrEmailTaken
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	if name != "" {
		if _, err := tx.CharacterByName(name); err == nil {
			return nil, ErrNameTaken
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}

	// Field validation.
	if len(name) <= 3 || len(req.Password) == 0 {
		return nil, ErrTooShort
	}
	if len(name) >= 21 || len(req.Password) > 64 {
		return nil, ErrTooLong
	}
	if !validUsernameRe.MatchString(name) {
		return nil, ErrInvalidName
	}
	if !validEmailRe.MatchString(email) {
		return nil, ErrInvalidEmail
	}
	if req.Password != req.Password2 {
		return nil, ErrPasswordMismatch
	}

	var settlement *store.Settlement
	if req.SettlementID > 0 {
		s, err := tx.SettlementByID(req.SettlementID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		if s != nil {
			if s.Destroyed != nil {
				return nil, ErrSettlementDestroyed
			}
			if !s.Open {
				return nil, ErrSettlementClosed
			}
			settlement = s
		}
	}

	var spawnX, spawnY int
	var existingMembers []store.SettlementMember
	provisional := false
	if settlement != nil {
		spawnX, spawnY = settlement.X, settlement.Y
		var err error
		existingMembers, err = tx.SettlementMembers(settlement.ID)
		if err != nil {
			return nil, err
		}
		provisional = len(existingMembers) != 0
	} else {
		tile, err := RandomSpawnableTile(tx, d, rng)
		if err != nil {
			return nil, err
		}
		spawnX, spawnY = tile.X, tile.Y
	}

	cost := req.BcryptCost
	if cost == 0 {
		cost = bcrypt.DefaultCost
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), cost)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	slug := Slugify(name)
	var settlementID int
	if settlement != nil {
		settlementID = settlement.ID
	}

	charID, err := tx.CreateCharacter(store.NewCharacter{
		Slug:                  slug,
		Name:                  name,
		Email:                 email,
		PasswordHash:          string(hash),
		X:                     spawnX,
		Y:                     spawnY,
		Z:                     0,
		SettlementID:          settlementID,
		SettlementProvisional: provisional,
		Now:                   now,
	})
	if err != nil {
		if errors.Is(err, store.ErrNameTaken) {
			return nil, ErrNameTaken
		}
		if errors.Is(err, store.ErrEmailTaken) {
			return nil, ErrEmailTaken
		}
		return nil, err
	}

	for _, si := range data.StartingItems {
		if err := tx.AddCharacterItem(charID, si.Item, si.Count); err != nil {
			return nil, err
		}
	}

	if settlement != nil {
		if err := tx.JoinSettlement(settlement.ID, charID, provisional, now); err != nil {
			return nil, err
		}
		isLeader := len(existingMembers) == 0
		if isLeader {
			if err := tx.SetSettlementLeader(settlement.ID, charID); err != nil {
				return nil, err
			}
		}

		// Notify the joiner and existing members, matching commands/join_settlement.coffee.
		joinPayload, err := json.Marshal(map[string]any{
			"settlement_id":   settlement.ID,
			"settlement_name": settlement.Name,
			"settlement_slug": settlement.Slug,
			"leader":          isLeader,
		})
		if err != nil {
			return nil, err
		}
		if _, err := tx.InsertMessage(store.ChatMessage{
			Tx:          newMessageTx(rng, now),
			Type:        "join",
			SenderID:    charID,
			SenderName:  name,
			SenderSlug:  slug,
			RecipientID: charID,
			Sent:        now,
			PayloadJSON: string(joinPayload),
		}); err != nil {
			return nil, err
		}

		if len(existingMembers) > 0 {
			nearbyPayload, err := json.Marshal(map[string]any{
				"settlement_id":   settlement.ID,
				"settlement_name": settlement.Name,
				"settlement_slug": settlement.Slug,
			})
			if err != nil {
				return nil, err
			}
			nearbyTx := newMessageTx(rng, now)
			for _, m := range existingMembers {
				if m.CharacterID == charID {
					continue
				}
				if _, err := tx.InsertMessage(store.ChatMessage{
					Tx:          nearbyTx,
					Type:        "join_nearby",
					SenderID:    charID,
					SenderName:  name,
					SenderSlug:  slug,
					RecipientID: m.CharacterID,
					Sent:        now,
					PayloadJSON: string(nearbyPayload),
				}); err != nil {
					return nil, err
				}
			}
		}
	}

	return tx.CharacterByID(charID)
}

func newMessageTx(rng *Rand, now time.Time) string {
	return fmt.Sprintf("%x-%08x", now.UnixNano(), rng.IntN(1<<31))
}

// OpenSettlement pairs an open settlement with its current member count for
// weighted home-page selection.
type OpenSettlement struct {
	Settlement  *store.Settlement
	MemberCount int
}

// SelectOpenSettlement picks an open settlement with higher weight given to
// smaller settlements, matching get_open_settlement in apps/website/routes/home.coffee.
//
// Coffee: apps/website/routes/home.coffee
func SelectOpenSettlement(open []OpenSettlement, rng *Rand) *OpenSettlement {
	if len(open) == 0 {
		return nil
	}
	const baseWeight = 2
	largestPop := 0
	for _, s := range open {
		if s.MemberCount > largestPop {
			largestPop = s.MemberCount
		}
	}
	totalWeight := 0
	weights := make([]int, len(open))
	for i, s := range open {
		w := baseWeight + largestPop - s.MemberCount
		if w < 1 {
			w = 1
		}
		weights[i] = w
		totalWeight += w
	}
	roll := rng.IntN(totalWeight)
	acc := 0
	for i, w := range weights {
		acc += w
		if roll < acc {
			return &open[i]
		}
	}
	return &open[len(open)-1]
}
