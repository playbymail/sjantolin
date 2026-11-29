// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"fmt"
	"time"

	"zombiezen.com/go/sqlite"
)

// Session is a row in sessions representing one logged-in browser.
// PossessorID is non-zero while a developer is possessing another character.
// Coffee: apps/shared_session.coffee, apps/game/routes/dev.coffee
type Session struct {
	TokenHash   string
	CharacterID int
	PossessorID int
	Developer   bool
	Created     time.Time
	Expires     time.Time
}

// CreateSession stores a new session row.
func (tx *Tx) CreateSession(s Session) error {
	return tx.exec(`INSERT INTO sessions (token_hash, character_id, possessor_id, developer, created, expires)
		VALUES (?, ?, ?, ?, ?, ?)`,
		s.TokenHash, s.CharacterID, nullableID(s.PossessorID), boolInt(s.Developer), unix(s.Created), unix(s.Expires))
}

// SessionByTokenHash returns the active session for tokenHash at now, or ErrNotFound.
func (tx *Tx) SessionByTokenHash(tokenHash string, now time.Time) (*Session, error) {
	var s *Session
	err := tx.query(`SELECT token_hash, character_id, COALESCE(possessor_id, 0), developer, created, expires
		FROM sessions
		WHERE token_hash = ? AND expires > ?`,
		func(stmt *sqlite.Stmt) error {
			s = &Session{
				TokenHash:   stmt.ColumnText(0),
				CharacterID: stmt.ColumnInt(1),
				PossessorID: stmt.ColumnInt(2),
				Developer:   stmt.ColumnBool(3),
				Created:     fromUnix(stmt.ColumnInt64(4)),
				Expires:     fromUnix(stmt.ColumnInt64(5)),
			}
			return nil
		}, tokenHash, unix(now))
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, fmt.Errorf("session: %w", ErrNotFound)
	}
	return s, nil
}

// UpdateSessionCharacter updates the active character and possessor for developer possession.
func (tx *Tx) UpdateSessionCharacter(tokenHash string, characterID, possessorID int) error {
	return tx.exec(`UPDATE sessions SET character_id = ?, possessor_id = ? WHERE token_hash = ?`,
		characterID, nullableID(possessorID), tokenHash)
}

// ExtendSession moves a session's expiry timestamp.
func (tx *Tx) ExtendSession(tokenHash string, expires time.Time) error {
	return tx.exec(`UPDATE sessions SET expires = ? WHERE token_hash = ?`, unix(expires), tokenHash)
}

// DeleteSession removes a session (logout).
func (tx *Tx) DeleteSession(tokenHash string) error {
	return tx.exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
}

// SetSessionsDeveloper applies a change to characterID's developer flag to the
// sessions it is logged in with, so the change takes effect without a new login.
// Revoking also ends any possession characterID is doing: those sessions return
// to characterID's own character.
func (tx *Tx) SetSessionsDeveloper(characterID int, dev bool) error {
	if !dev {
		if err := tx.exec(`UPDATE sessions SET character_id = possessor_id, possessor_id = NULL WHERE possessor_id = ?`,
			characterID); err != nil {
			return err
		}
	}
	return tx.exec(`UPDATE sessions SET developer = ? WHERE character_id = ? AND possessor_id IS NULL`,
		boolInt(dev), characterID)
}

// DeleteCharacterSessions logs characterID out everywhere: it deletes every
// session logged in as characterID, including sessions where characterID is
// possessing another character. The session whose hash is exceptTokenHash is
// kept; pass "" to delete them all. Sessions where a developer possesses
// characterID belong to the developer and are not affected.
func (tx *Tx) DeleteCharacterSessions(characterID int, exceptTokenHash string) error {
	return tx.exec(`DELETE FROM sessions
		WHERE ((character_id = ? AND possessor_id IS NULL) OR possessor_id = ?)
		  AND token_hash <> ?`,
		characterID, characterID, exceptTokenHash)
}

// DeleteExpiredSessions prunes sessions expired at or before now.
func (tx *Tx) DeleteExpiredSessions(now time.Time) error {
	return tx.exec(`DELETE FROM sessions WHERE expires <= ?`, unix(now))
}
