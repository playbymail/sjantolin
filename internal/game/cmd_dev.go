// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"errors"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// DevView holds the state needed to render GET /game/dev.
//
// Coffee: apps/game/routes/dev.coffee
type DevView struct {
	Character           *store.Character
	CharacterSettlement *store.Settlement
	CenterTile          *store.Tile
	CenterTerrain       *data.Terrain
	CenterBuilding      *data.Building
	Settlements         []*store.Settlement
}

// LoadDevView loads developer tool context for charID's current tile.
//
// Coffee: apps/game/routes/dev.coffee
func LoadDevView(tx *store.Tx, d *data.Data, charID int) (*DevView, error) {
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return nil, err
	}
	var charSettlement *store.Settlement
	if char.SettlementID != 0 {
		s, err := tx.SettlementByID(char.SettlementID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		charSettlement = s
	}
	tile, err := loadTileOrSynthetic(tx, char.X, char.Y, char.Z)
	if err != nil {
		return nil, err
	}
	terrain := d.Terrains[tile.Terrain]
	if terrain == nil {
		terrain = d.Terrains[defaultTerrainForZ(tile.Z)]
	}
	var building *data.Building
	if tile.Building != "" {
		building = d.Buildings[tile.Building]
	}
	settlements, err := tx.AllSettlements()
	if err != nil {
		return nil, err
	}
	return &DevView{
		Character:           char,
		CharacterSettlement: charSettlement,
		CenterTile:          tile,
		CenterTerrain:       terrain,
		CenterBuilding:      building,
		Settlements:         settlements,
	}, nil
}

// DevReplenishAP sets charID's AP to full (100.0 AP).
//
// Coffee: apps/game/routes/dev.coffee
func DevReplenishAP(tx *store.Tx, charID int) error {
	return tx.SetCharacterAP(charID, int(data.MaxAP*1000))
}

// DevReplenishHP restores charID's HP to 50.
//
// Coffee: apps/game/routes/dev.coffee
func DevReplenishHP(tx *store.Tx, now time.Time, charID int) error {
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return err
	}
	return tx.UpdateCharacterHP(char.ID, char.HP, 50, now.UTC())
}

// DevDaze sets charID's HP to 0 and records last_death without incrementing deaths.
//
// Coffee: apps/game/routes/dev.coffee
func DevDaze(tx *store.Tx, now time.Time, charID int) error {
	now = now.UTC()
	return tx.SetCharacterHP(charID, 0, &now)
}

// DevDestroyBuilding destroys the building on charID's current tile.
//
// Coffee: apps/game/routes/dev.coffee
// Coffee: commands/destroy_building.coffee
func DevDestroyBuilding(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, charID int) error {
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return err
	}
	tile, err := loadTileOrSynthetic(tx, char.X, char.Y, char.Z)
	if err != nil {
		return err
	}
	if tile.Building == "" {
		return userError("There is no building here.")
	}
	return DestroyBuilding(tx, d, now, rng, char, tile)
}

// DevRemovePlayer deletes a player by slug along with their membership and chat messages.
//
// Coffee: apps/game/routes/dev.coffee
// Coffee: commands/remove_player.coffee
func DevRemovePlayer(tx *store.Tx, slug string) error {
	char, err := tx.CharacterBySlug(slug)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return userError("Unknown Player")
		}
		return err
	}
	return tx.RemovePlayer(char.ID)
}

// DevSetBanned sets or clears the banned flag for the player with slug.
//
// Coffee: apps/game/routes/dev.coffee
func DevSetBanned(tx *store.Tx, slug string, banned bool) error {
	char, err := tx.CharacterBySlug(slug)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return userError("Unknown Player")
		}
		return err
	}
	return tx.SetCharacterBanned(char.ID, banned)
}

// DevAnnounce broadcasts a global announcement message to every player character.
//
// Coffee: commands/announce.coffee
// Coffee: apps/game/routes/dev.coffee
func DevAnnounce(tx *store.Tx, now time.Time, rng *Rand, text string) error {
	return BroadcastMessage(tx, rng, now, "announcement", nil, nil, "", text, MessagePayload{})
}

// DevTeleportToCoords teleports charID to (x, y, z). z must be 0 (exterior)
// or 1 (interior), and z = 1 requires a building with an interior on the
// exterior tile (x, y, 0); anything else is refused with "Invalid Coords"
// rather than placing the character on a tile that does not exist in the
// world (issue #5).
//
// Coffee: apps/game/routes/dev.coffee
func DevTeleportToCoords(tx *store.Tx, d *data.Data, now time.Time, charID, x, y, z int) error {
	switch z {
	case 0:
	case 1:
		outside, err := loadTileOrSynthetic(tx, x, y, 0)
		if err != nil {
			return err
		}
		b := d.Buildings[outside.Building]
		if outside.Building == "" || b == nil || b.Interior == "" {
			return userError("Invalid Coords: there is no building with an interior there.")
		}
	default:
		return userError("Invalid Coords: z must be 0 (outside) or 1 (inside).")
	}
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return err
	}
	return Teleport(tx, d, now, char, x, y, z)
}

// DevTeleportToCharacter teleports charID to targetName's current coordinates.
//
// Coffee: apps/game/routes/dev.coffee
func DevTeleportToCharacter(tx *store.Tx, d *data.Data, now time.Time, charID int, targetName string) error {
	targetName = strings.TrimSpace(targetName)
	if targetName == "" {
		return userError("Invalid target.")
	}
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return err
	}
	target, err := tx.CharacterByName(targetName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return userError("Invalid target.")
		}
		return err
	}
	return Teleport(tx, d, now, char, target.X, target.Y, target.Z)
}

// DevTeleportToRandomTile teleports charID to a random spawnable exterior tile.
//
// Coffee: apps/game/routes/dev.coffee
func DevTeleportToRandomTile(tx *store.Tx, d *data.Data, now time.Time, rng *Rand, charID int) error {
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return err
	}
	tile, err := RandomSpawnableTile(tx, d, rng)
	if err != nil {
		return err
	}
	return Teleport(tx, d, now, char, tile.X, tile.Y, 0)
}

// DevSpawnCreature spawns creatureID on charID's current tile.
//
// Coffee: apps/game/routes/dev.coffee
// Coffee: commands/create_creature.coffee
func DevSpawnCreature(tx *store.Tx, d *data.Data, now time.Time, charID int, creatureID string) (int, error) {
	cr := d.Creatures[creatureID]
	if cr == nil {
		return 0, userError("Invalid Creature")
	}
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return 0, err
	}
	return tx.CreateCreature(store.NewCreature{
		CreatureType: cr.ID,
		Name:         cr.Name,
		X:            char.X,
		Y:            char.Y,
		Z:            char.Z,
		HP:           cr.HP,
		Now:          now.UTC(),
	})
}

// DevPaintTile sets terrainID and regionID on (x, y, z), creating the tile if absent.
//
// Coffee: commands/paint.coffee
// Coffee: apps/game/routes/dev.coffee
func DevPaintTile(tx *store.Tx, d *data.Data, x, y, z int, terrainID, regionID string) error {
	if d.Terrains[terrainID] == nil {
		return userError("Invalid Terrain")
	}
	if regionID != "" && d.Regions[regionID] == nil {
		return userError("Invalid Region")
	}
	return tx.UpsertTile(x, y, z, terrainID, regionID)
}

// ManagePaintTile updates or creates exterior tile (x, y, 0) for POST /manage/api/map.
// Empty terrain or region preserves the existing tile's value (or defaults to
// DefaultTerrain / "" when creating a new tile). Returns created=true if inserted.
//
// Coffee: apps/manage/routes/map.coffee
func ManagePaintTile(tx *store.Tx, d *data.Data, x, y int, terrainID, regionID string) (created bool, err error) {
	terrainID = strings.TrimSpace(terrainID)
	regionID = strings.TrimSpace(regionID)
	if terrainID != "" && d.Terrains[terrainID] == nil {
		return false, userError("Invalid Terrain")
	}
	if regionID != "" && d.Regions[regionID] == nil {
		return false, userError("Invalid Region")
	}

	existing, err := tx.TileAt(x, y, 0)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return false, err
		}
		if terrainID == "" {
			terrainID = data.DefaultTerrain
		}
		if err := tx.UpsertTile(x, y, 0, terrainID, regionID); err != nil {
			return false, err
		}
		return true, nil
	}

	if terrainID == "" {
		terrainID = existing.Terrain
	}
	if regionID == "" {
		regionID = existing.Region
	}
	if err := tx.UpsertTile(x, y, 0, terrainID, regionID); err != nil {
		return false, err
	}
	return false, nil
}

// MaxMaterializeQuantity is the largest stack DevMaterializeItem creates in
// one call. The CoffeeScript had no limit; an unbounded quantity let one
// request create stacks large enough to stall page renders (issue #6).
const MaxMaterializeQuantity = 10000

// DevMaterializeItem adds quantity of itemID to charID's inventory.
//
// Coffee: apps/game/routes/dev.coffee
func DevMaterializeItem(tx *store.Tx, d *data.Data, charID int, itemID string, quantity int) error {
	if itemID == "" || d.Items[itemID] == nil {
		return userError("Invalid item.")
	}
	if quantity <= 0 {
		quantity = 1
	}
	if quantity > MaxMaterializeQuantity {
		return userErrorf("Quantity must be at most %d.", MaxMaterializeQuantity)
	}
	return tx.AddCharacterItem(charID, itemID, quantity)
}

// DevConstructBuilding constructs buildingID on charID's current tile.
//
// Coffee: apps/game/routes/dev.coffee
func DevConstructBuilding(tx *store.Tx, d *data.Data, charID int, buildingID string) error {
	b := d.Buildings[buildingID]
	if b == nil {
		return userError("Invalid building.")
	}
	char, err := tx.CharacterByID(charID)
	if err != nil {
		return err
	}
	tile, err := loadTileOrSynthetic(tx, char.X, char.Y, char.Z)
	if err != nil {
		return err
	}
	return CreateBuilding(tx, tile, b, false)
}

// LookupPlayer finds a player character by email, name, or slug (in that order).
func LookupPlayer(tx *store.Tx, identifier string) (*store.Character, error) {
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return nil, store.ErrNotFound
	}
	if strings.Contains(identifier, "@") {
		if c, err := tx.CharacterByEmail(identifier); err == nil {
			return c, nil
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	if c, err := tx.CharacterByName(identifier); err == nil {
		return c, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	return tx.CharacterBySlug(identifier)
}

// AdminSetDeveloper sets or clears the developer flag on a player identified by
// email, name, or slug. The change applies to the player's existing sessions at
// once; revoking also ends any possession the player is doing.
func AdminSetDeveloper(tx *store.Tx, identifier string, dev bool) (*store.Character, error) {
	c, err := LookupPlayer(tx, identifier)
	if err != nil {
		return nil, err
	}
	if err := tx.SetCharacterDeveloper(c.ID, dev); err != nil {
		return nil, err
	}
	// Sessions copy the developer flag at login; update them so a grant or
	// revocation takes effect immediately rather than at the next login.
	if err := tx.SetSessionsDeveloper(c.ID, dev); err != nil {
		return nil, err
	}
	c.Developer = dev
	return c, nil
}

// AdminSetBanned sets or clears the banned flag on a player identified by email,
// name, or slug.
func AdminSetBanned(tx *store.Tx, identifier string, banned bool) (*store.Character, error) {
	c, err := LookupPlayer(tx, identifier)
	if err != nil {
		return nil, err
	}
	if err := tx.SetCharacterBanned(c.ID, banned); err != nil {
		return nil, err
	}
	c.Banned = banned
	return c, nil
}

// AdminChangePassword replaces a player's password hash and logs the player out
// of every existing session.
//
// Coffee: commands/change_password.coffee
// Coffee: bin/admin/change_password
func AdminChangePassword(tx *store.Tx, identifier, password string, bcryptCost int) (*store.Character, error) {
	if password == "" {
		return nil, userError("password cannot be empty")
	}
	c, err := LookupPlayer(tx, identifier)
	if err != nil {
		return nil, err
	}
	if bcryptCost == 0 {
		bcryptCost = bcrypt.DefaultCost
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return nil, err
	}
	if err := tx.SetCharacterPassword(c.ID, string(hash)); err != nil {
		return nil, err
	}
	// A password reset must lock out anyone already logged in with the old one.
	if err := tx.DeleteCharacterSessions(c.ID, ""); err != nil {
		return nil, err
	}
	c.PasswordHash = string(hash)
	return c, nil
}

// AdminGrantBadge awards badgeID to a player identified by email, name, or slug.
//
// Coffee: commands/grant_badge.coffee
// Coffee: bin/admin/grant_badge
func AdminGrantBadge(tx *store.Tx, d *data.Data, now time.Time, identifier, badgeID string) (*store.Character, error) {
	if d.Badges[badgeID] == nil {
		return nil, userError("Invalid Badge")
	}
	c, err := LookupPlayer(tx, identifier)
	if err != nil {
		return nil, err
	}
	if err := tx.GrantBadge(c.ID, badgeID, now.UTC()); err != nil {
		return nil, err
	}
	return c, nil
}

// AdminGrantAP restores a player's AP to full (MaxAP = 100.0).
func AdminGrantAP(tx *store.Tx, identifier string) (*store.Character, error) {
	c, err := LookupPlayer(tx, identifier)
	if err != nil {
		return nil, err
	}
	if err := DevReplenishAP(tx, c.ID); err != nil {
		return nil, err
	}
	c.APMilli = int(data.MaxAP * 1000)
	return c, nil
}
