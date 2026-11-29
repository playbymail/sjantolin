// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"fmt"

	"zombiezen.com/go/sqlite"
)

// Tile represents a row in tiles.
// Coffee: commands/create_tile.coffee
type Tile struct {
	X, Y, Z       int
	Terrain       string
	Region        string
	Building      string
	HP            int
	HQ            bool
	Writing       string
	Searches      int
	OveruseTenths int
	Watered       bool
	SettlementID  int // 0 if unincorporated
}

const tileColumns = `x, y, z, terrain, region, building, hp, hq, writing, searches, overuse_tenths, watered, settlement_id`

func scanTile(stmt *sqlite.Stmt) *Tile {
	return &Tile{
		X:             stmt.ColumnInt(0),
		Y:             stmt.ColumnInt(1),
		Z:             stmt.ColumnInt(2),
		Terrain:       stmt.ColumnText(3),
		Region:        stmt.ColumnText(4),
		Building:      stmt.ColumnText(5),
		HP:            stmt.ColumnInt(6),
		HQ:            stmt.ColumnBool(7),
		Writing:       stmt.ColumnText(8),
		Searches:      stmt.ColumnInt(9),
		OveruseTenths: stmt.ColumnInt(10),
		Watered:       stmt.ColumnBool(11),
		SettlementID:  stmt.ColumnInt(12),
	}
}

// UpsertTile inserts or updates a tile's terrain and region.
// Coffee: commands/create_tile.coffee, commands/paint.coffee
func (tx *Tx) UpsertTile(x, y, z int, terrain, region string) error {
	return tx.exec(`INSERT INTO tiles (x, y, z, terrain, region) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (x, y, z) DO UPDATE SET terrain = excluded.terrain, region = excluded.region`,
		x, y, z, terrain, region)
}

// EnsureTile guarantees a row exists at (x, y, z) using defaultTerrain when
// inserting, and returns the resulting tile.
// Coffee: commands/create_tile.coffee
func (tx *Tx) EnsureTile(x, y, z int, defaultTerrain string) (*Tile, error) {
	if err := tx.exec(`INSERT OR IGNORE INTO tiles (x, y, z, terrain) VALUES (?, ?, ?, ?)`,
		x, y, z, defaultTerrain); err != nil {
		return nil, err
	}
	return tx.TileAt(x, y, z)
}

// SetTileTerrain updates only a tile's terrain column.
// Coffee: commands/give/terrain.coffee
func (tx *Tx) SetTileTerrain(x, y, z int, terrain string) error {
	return tx.exec("UPDATE tiles SET terrain = ? WHERE x = ? AND y = ? AND z = ?", terrain, x, y, z)
}

// TileAt returns the tile at (x, y, z), or ErrNotFound.
// Coffee: queries/get_tile_by_coords.coffee
func (tx *Tx) TileAt(x, y, z int) (*Tile, error) {
	var t *Tile
	err := tx.query("SELECT "+tileColumns+" FROM tiles WHERE x = ? AND y = ? AND z = ?",
		func(stmt *sqlite.Stmt) error {
			t = scanTile(stmt)
			return nil
		}, x, y, z)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, fmt.Errorf("tile (%d,%d,%d): %w", x, y, z, ErrNotFound)
	}
	return t, nil
}

// TilesInRect returns all tiles on floor z with x in [minX, maxX] and y in [minY, maxY],
// ordered by y then x.
// Coffee: queries/tiles_in_square_around.coffee
func (tx *Tx) TilesInRect(minX, maxX, minY, maxY, z int) ([]*Tile, error) {
	var list []*Tile
	err := tx.query("SELECT "+tileColumns+" FROM tiles WHERE z = ? AND x BETWEEN ? AND ? AND y BETWEEN ? AND ? ORDER BY y, x",
		func(stmt *sqlite.Stmt) error {
			list = append(list, scanTile(stmt))
			return nil
		}, z, minX, maxX, minY, maxY)
	return list, err
}

// AllTilesByZ returns all tiles on floor z ordered by y then x.
// Coffee: queries/all_tiles.coffee
func (tx *Tx) AllTilesByZ(z int) ([]*Tile, error) {
	var list []*Tile
	err := tx.query("SELECT "+tileColumns+" FROM tiles WHERE z = ? ORDER BY y, x",
		func(stmt *sqlite.Stmt) error {
			list = append(list, scanTile(stmt))
			return nil
		}, z)
	return list, err
}

// CountTiles returns the number of exterior (z=0) tiles in the world.
// Coffee: queries/squares.coffee
func (tx *Tx) CountTiles() (int, error) {
	n, _, err := tx.queryInt64("SELECT COUNT(*) FROM tiles WHERE z = 0")
	return int(n), err
}

// CountNonDefaultTiles returns the number of exterior (z=0) tiles whose terrain
// differs from defaultTerrain.
// Coffee: queries/get_random_tile.coffee
func (tx *Tx) CountNonDefaultTiles(defaultTerrain string) (int, error) {
	n, _, err := tx.queryInt64("SELECT COUNT(*) FROM tiles WHERE z = 0 AND terrain != ?", defaultTerrain)
	return int(n), err
}

// NonDefaultTileAtOffset returns the exterior (z=0) non-default tile at offset
// (0-based, ordered by y then x), or ErrNotFound.
// Coffee: queries/get_random_tile.coffee
func (tx *Tx) NonDefaultTileAtOffset(defaultTerrain string, offset int) (*Tile, error) {
	var t *Tile
	err := tx.query("SELECT "+tileColumns+" FROM tiles WHERE z = 0 AND terrain != ? ORDER BY y, x LIMIT 1 OFFSET ?",
		func(stmt *sqlite.Stmt) error {
			t = scanTile(stmt)
			return nil
		}, defaultTerrain, offset)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, fmt.Errorf("tile offset %d: %w", offset, ErrNotFound)
	}
	return t, nil
}

// SetTileBuilding sets the building, HP, and HQ flag on a tile.
// Coffee: commands/create_building.coffee
func (tx *Tx) SetTileBuilding(x, y, z int, building string, hp int, hq bool) error {
	return tx.exec("UPDATE tiles SET building = ?, hp = ?, hq = ? WHERE x = ? AND y = ? AND z = ?",
		building, hp, boolInt(hq), x, y, z)
}

// ClearTileBuilding removes a building and its HP, HQ flag, and inscription from a tile.
// Coffee: commands/remove_building.coffee
func (tx *Tx) ClearTileBuilding(x, y, z int) error {
	return tx.exec("UPDATE tiles SET building = '', hp = 0, hq = 0, writing = '' WHERE x = ? AND y = ? AND z = ?",
		x, y, z)
}

// DeleteTile deletes a tile row (e.g. an interior z=1 tile when a building is destroyed).
// Coffee: commands/remove_building.coffee
func (tx *Tx) DeleteTile(x, y, z int) error {
	return tx.exec("DELETE FROM tiles WHERE x = ? AND y = ? AND z = ?", x, y, z)
}

// UpdateTileHP adjusts a tile's HP by delta, clamping to [0, maxHP].
// Coffee: commands/give/tile_hp.coffee, commands/take/tile_hp.coffee
func (tx *Tx) UpdateTileHP(x, y, z, delta, maxHP int) error {
	return tx.exec("UPDATE tiles SET hp = MIN(?, MAX(0, hp + ?)) WHERE x = ? AND y = ? AND z = ?",
		maxHP, delta, x, y, z)
}

// SetTileWriting updates the inscription on a tile.
// Coffee: commands/write.coffee
func (tx *Tx) SetTileWriting(x, y, z int, writing string) error {
	return tx.exec("UPDATE tiles SET writing = ? WHERE x = ? AND y = ? AND z = ?", writing, x, y, z)
}

// IncrementTileSearches increments a tile's daily search counter.
// Coffee: commands/increment_search.coffee
func (tx *Tx) IncrementTileSearches(x, y, z int) error {
	return tx.exec("UPDATE tiles SET searches = searches + 1 WHERE x = ? AND y = ? AND z = ?", x, y, z)
}

// SetTileWatered marks or unmarks a field tile as watered.
// Coffee: commands/water_field.coffee
func (tx *Tx) SetTileWatered(x, y, z int, watered bool) error {
	return tx.exec("UPDATE tiles SET watered = ? WHERE x = ? AND y = ? AND z = ?", boolInt(watered), x, y, z)
}

// AddTileOveruse adds deltaTenths to a tile's overuse counter (clamped >= 0).
// Coffee: commands/increase_overuse.coffee
func (tx *Tx) AddTileOveruse(x, y, z, deltaTenths int) error {
	return tx.exec("UPDATE tiles SET overuse_tenths = MAX(0, overuse_tenths + ?) WHERE x = ? AND y = ? AND z = ?",
		deltaTenths, x, y, z)
}

// SetTileSettlement sets or clears (settlementID == 0) a tile's owning settlement.
func (tx *Tx) SetTileSettlement(x, y, z, settlementID int) error {
	return tx.exec("UPDATE tiles SET settlement_id = ? WHERE x = ? AND y = ? AND z = ?",
		nullableID(settlementID), x, y, z)
}

// AddTileItem adds count (> 0) of itemID to the tile's ground/stockpile inventory.
func (tx *Tx) AddTileItem(x, y, z int, itemID string, count int) error {
	if count <= 0 {
		return nil
	}
	return tx.exec(`INSERT INTO tile_items (x, y, z, item_id, count) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (x, y, z, item_id) DO UPDATE SET count = count + excluded.count`,
		x, y, z, itemID, count)
}

// RemoveTileItem subtracts count (> 0) of itemID from a tile's inventory,
// deleting the row when the remaining count reaches zero.
func (tx *Tx) RemoveTileItem(x, y, z int, itemID string, count int) error {
	if count <= 0 {
		return nil
	}
	cur, ok, err := tx.queryInt64("SELECT count FROM tile_items WHERE x = ? AND y = ? AND z = ? AND item_id = ?",
		x, y, z, itemID)
	if err != nil || !ok {
		return err
	}
	if int(cur) <= count {
		return tx.exec("DELETE FROM tile_items WHERE x = ? AND y = ? AND z = ? AND item_id = ?", x, y, z, itemID)
	}
	return tx.exec("UPDATE tile_items SET count = count - ? WHERE x = ? AND y = ? AND z = ? AND item_id = ?",
		count, x, y, z, itemID)
}

// TileItems returns all item stacks on tile (x, y, z) ordered by item ID.
func (tx *Tx) TileItems(x, y, z int) ([]ItemStack, error) {
	var items []ItemStack
	err := tx.query("SELECT item_id, count FROM tile_items WHERE x = ? AND y = ? AND z = ? ORDER BY item_id",
		func(stmt *sqlite.Stmt) error {
			items = append(items, ItemStack{
				ItemID: stmt.ColumnText(0),
				Count:  stmt.ColumnInt(1),
			})
			return nil
		}, x, y, z)
	return items, err
}

// TilesWithBuilding returns all tiles that currently have building, ordered by z, y, x.
// Coffee: bin/tick_hourly/diminish_campfires
func (tx *Tx) TilesWithBuilding(building string) ([]*Tile, error) {
	var list []*Tile
	err := tx.query("SELECT "+tileColumns+" FROM tiles WHERE building = ? ORDER BY z, y, x",
		func(stmt *sqlite.Stmt) error {
			list = append(list, scanTile(stmt))
			return nil
		}, building)
	return list, err
}

// ExteriorTilesWithBuildings returns all z=0 tiles that have any building, ordered by y, x.
// Coffee: bin/tick_day/storms
func (tx *Tx) ExteriorTilesWithBuildings() ([]*Tile, error) {
	var list []*Tile
	err := tx.query("SELECT "+tileColumns+" FROM tiles WHERE z = 0 AND building != '' ORDER BY y, x",
		func(stmt *sqlite.Stmt) error {
			list = append(list, scanTile(stmt))
			return nil
		})
	return list, err
}

// TilesByRegionZ returns all tiles in region on floor z, ordered by y, x.
// Coffee: bin/tick_day/spawn_creatures
func (tx *Tx) TilesByRegionZ(region string, z int) ([]*Tile, error) {
	var list []*Tile
	err := tx.query("SELECT "+tileColumns+" FROM tiles WHERE region = ? AND z = ? ORDER BY y, x",
		func(stmt *sqlite.Stmt) error {
			list = append(list, scanTile(stmt))
			return nil
		}, region, z)
	return list, err
}

// GrowingFields returns all field tiles with hp strictly between minHP and maxHP, ordered by z, y, x.
// Coffee: bin/tick_day/grow_fields
func (tx *Tx) GrowingFields(minHP, maxHP int) ([]*Tile, error) {
	var list []*Tile
	err := tx.query("SELECT "+tileColumns+" FROM tiles WHERE building = 'field' AND hp > ? AND hp < ? ORDER BY z, y, x",
		func(stmt *sqlite.Stmt) error {
			list = append(list, scanTile(stmt))
			return nil
		}, minHP, maxHP)
	return list, err
}

// DecayTileOveruse reduces overuse_tenths by deltaTenths (clamped >= 0) on all overused tiles.
// Coffee: bin/tick_day/grow_fields
func (tx *Tx) DecayTileOveruse(deltaTenths int) error {
	return tx.exec("UPDATE tiles SET overuse_tenths = MAX(0, overuse_tenths - ?) WHERE overuse_tenths > 0", deltaTenths)
}

// ClearAllTilesWatered unmarks all watered tiles.
// Coffee: bin/tick_day/grow_fields
func (tx *Tx) ClearAllTilesWatered() error {
	return tx.exec("UPDATE tiles SET watered = 0 WHERE watered != 0")
}

// ResetAllTileSearches resets the daily search counter to 0 on all tiles.
// Coffee: bin/tick_day/restore_search_odds
func (tx *Tx) ResetAllTileSearches() error {
	return tx.exec("UPDATE tiles SET searches = 0 WHERE searches != 0")
}

// TilesWithItems returns all tiles that currently hold at least one item stack, ordered by z, y, x.
// Coffee: bin/tick_day/rot_food, bin/tick_day/decay_dropped_items
func (tx *Tx) TilesWithItems() ([]*Tile, error) {
	var list []*Tile
	err := tx.query(`SELECT DISTINCT t.x, t.y, t.z, t.terrain, t.region, t.building, t.hp, t.hq,
			t.writing, t.searches, t.overuse_tenths, t.watered, t.settlement_id
		FROM tiles t
		JOIN tile_items ti ON ti.x = t.x AND ti.y = t.y AND ti.z = t.z
		ORDER BY t.z, t.y, t.x`,
		func(stmt *sqlite.Stmt) error {
			list = append(list, scanTile(stmt))
			return nil
		})
	return list, err
}
