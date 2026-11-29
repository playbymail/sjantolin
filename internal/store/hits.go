// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"time"

	"zombiezen.com/go/sqlite"
)

// Hit records daily request counts per character and IP address.
// Coffee: apps/website/middleware/track_hits.coffee
type Hit struct {
	CharacterID int
	IP          string
	DateKey     string
	Hits        int
	LastAccess  time.Time
}

// RecordHit increments the daily hit counter for (characterID, ip, dateKey).
// Coffee: apps/website/middleware/track_hits.coffee
func (tx *Tx) RecordHit(characterID int, ip, dateKey string, now time.Time) error {
	return tx.exec(`INSERT INTO hits (character_id, ip, date_key, hits, last_access)
		VALUES (?, ?, ?, 1, ?)
		ON CONFLICT (character_id, ip, date_key)
		DO UPDATE SET hits = hits + 1, last_access = excluded.last_access`,
		characterID, ip, dateKey, unix(now))
}

// HitsByCharacter returns hit records for characterID, newest first.
// Coffee: queries/hits_by_character.coffee
func (tx *Tx) HitsByCharacter(characterID int) ([]Hit, error) {
	var list []Hit
	err := tx.query(`SELECT character_id, ip, date_key, hits, last_access
		FROM hits WHERE character_id = ? ORDER BY last_access DESC`,
		func(stmt *sqlite.Stmt) error {
			list = append(list, Hit{
				CharacterID: stmt.ColumnInt(0),
				IP:          stmt.ColumnText(1),
				DateKey:     stmt.ColumnText(2),
				Hits:        stmt.ColumnInt(3),
				LastAccess:  fromUnix(stmt.ColumnInt64(4)),
			})
			return nil
		}, characterID)
	return list, err
}

// HitsByIP returns hit records for ip, newest first.
// Coffee: queries/hits_by_ip.coffee
func (tx *Tx) HitsByIP(ip string) ([]Hit, error) {
	var list []Hit
	err := tx.query(`SELECT character_id, ip, date_key, hits, last_access
		FROM hits WHERE ip = ? ORDER BY last_access DESC`,
		func(stmt *sqlite.Stmt) error {
			list = append(list, Hit{
				CharacterID: stmt.ColumnInt(0),
				IP:          stmt.ColumnText(1),
				DateKey:     stmt.ColumnText(2),
				Hits:        stmt.ColumnInt(3),
				LastAccess:  fromUnix(stmt.ColumnInt64(4)),
			})
			return nil
		}, ip)
	return list, err
}
