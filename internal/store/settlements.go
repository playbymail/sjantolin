// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"fmt"
	"time"

	"zombiezen.com/go/sqlite"
)

// Settlement represents a row in settlements.
// Coffee: commands/create_settlement.coffee
type Settlement struct {
	ID               int
	Slug             string
	Name             string
	Motto            string
	Open             bool
	Description      string
	WebsiteURL       string
	ImageURL         string
	X, Y             int
	Region           string
	Radius           int
	Founded          time.Time
	Destroyed        *time.Time
	FounderID        int
	LeaderID         int
	DestroyerID      int
	LeaderTitle      string
	MemberTitle      string
	ProvisionalTitle string
	Favor            int
}

// SettlementMember represents a row in settlement_members joined with basic character info.
type SettlementMember struct {
	SettlementID int
	CharacterID  int
	Name         string
	Slug         string
	Joined       time.Time
	Provisional  bool
	VotingForID  int
}

// NewSettlement holds the inputs to found a settlement.
type NewSettlement struct {
	Slug      string
	Name      string
	X, Y      int
	Region    string
	Radius    int
	FounderID int
	Now       time.Time
}

const settlementColumns = `id, slug, name, motto, open, description, website_url, image_url,
	x, y, region, radius, founded, destroyed, founder_id, leader_id, destroyer_id,
	leader_title, member_title, provisional_title, favor`

func scanSettlement(stmt *sqlite.Stmt) *Settlement {
	return &Settlement{
		ID:               stmt.ColumnInt(0),
		Slug:             stmt.ColumnText(1),
		Name:             stmt.ColumnText(2),
		Motto:            stmt.ColumnText(3),
		Open:             stmt.ColumnBool(4),
		Description:      stmt.ColumnText(5),
		WebsiteURL:       stmt.ColumnText(6),
		ImageURL:         stmt.ColumnText(7),
		X:                stmt.ColumnInt(8),
		Y:                stmt.ColumnInt(9),
		Region:           stmt.ColumnText(10),
		Radius:           stmt.ColumnInt(11),
		Founded:          fromUnix(stmt.ColumnInt64(12)),
		Destroyed:        fromNullableUnix(stmt, 13),
		FounderID:        stmt.ColumnInt(14),
		LeaderID:         stmt.ColumnInt(15),
		DestroyerID:      stmt.ColumnInt(16),
		LeaderTitle:      stmt.ColumnText(17),
		MemberTitle:      stmt.ColumnText(18),
		ProvisionalTitle: stmt.ColumnText(19),
		Favor:            stmt.ColumnInt(20),
	}
}

func (tx *Tx) oneSettlement(query string, args ...any) (*Settlement, error) {
	var s *Settlement
	err := tx.query(query, func(stmt *sqlite.Stmt) error {
		s = scanSettlement(stmt)
		return nil
	}, args...)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, fmt.Errorf("settlement: %w", ErrNotFound)
	}
	return s, nil
}

// CreateSettlement inserts a new settlement, adds its founder as the initial
// non-provisional member and leader voting for themselves, and updates the
// founder's character record.
// Coffee: commands/create_settlement.coffee
func (tx *Tx) CreateSettlement(n NewSettlement) (int, error) {
	if _, taken, err := tx.queryInt64(
		`SELECT 1 FROM settlements WHERE name = ? COLLATE NOCASE OR slug = ?`,
		n.Name, n.Slug,
	); err != nil {
		return 0, err
	} else if taken {
		return 0, fmt.Errorf("settlement %q: %w", n.Name, ErrNameTaken)
	}

	nowSec := unix(n.Now)
	if n.Radius <= 0 {
		n.Radius = 5
	}
	err := tx.exec(`INSERT INTO settlements (
			slug, name, x, y, region, radius, founded, founder_id, leader_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.Slug, n.Name, n.X, n.Y, n.Region, n.Radius, nowSec,
		nullableID(n.FounderID), nullableID(n.FounderID),
	)
	if err != nil {
		return 0, err
	}
	id := int(tx.conn.LastInsertRowID())

	if n.FounderID != 0 {
		err = tx.exec(`INSERT INTO settlement_members (settlement_id, character_id, joined, provisional, voting_for_id)
			VALUES (?, ?, ?, 0, ?)`, id, n.FounderID, nowSec, n.FounderID)
		if err != nil {
			return 0, err
		}
		err = tx.exec(`UPDATE characters
			SET settlement_id = ?, settlement_joined = ?, settlement_provisional = 0
			WHERE id = ?`, id, nowSec, n.FounderID)
		if err != nil {
			return 0, err
		}
	}
	return id, nil
}

// SettlementByID returns the settlement with id, or ErrNotFound.
// Coffee: queries/get_settlement.coffee
func (tx *Tx) SettlementByID(id int) (*Settlement, error) {
	return tx.oneSettlement("SELECT "+settlementColumns+" FROM settlements WHERE id = ?", id)
}

// SettlementBySlug returns the settlement with slug, or ErrNotFound.
// Coffee: queries/get_settlement_by_slug.coffee
func (tx *Tx) SettlementBySlug(slug string) (*Settlement, error) {
	return tx.oneSettlement("SELECT "+settlementColumns+" FROM settlements WHERE slug = ?", slug)
}

// AllSettlements returns all settlements ordered by name.
// Coffee: queries/all_settlements.coffee
func (tx *Tx) AllSettlements() ([]*Settlement, error) {
	var list []*Settlement
	err := tx.query("SELECT "+settlementColumns+" FROM settlements ORDER BY name COLLATE NOCASE, id", func(stmt *sqlite.Stmt) error {
		list = append(list, scanSettlement(stmt))
		return nil
	})
	return list, err
}

// SettlementMemberCounts returns the member count for each settlement that has
// at least one member.
func (tx *Tx) SettlementMemberCounts() (map[int]int, error) {
	counts := make(map[int]int)
	err := tx.query(`SELECT settlement_id, COUNT(*) FROM settlement_members GROUP BY settlement_id`,
		func(stmt *sqlite.Stmt) error {
			counts[stmt.ColumnInt(0)] = stmt.ColumnInt(1)
			return nil
		})
	return counts, err
}

// SetSettlementOpen marks a settlement open or closed to new registrations.
func (tx *Tx) SetSettlementOpen(settlementID int, open bool) error {
	return tx.exec("UPDATE settlements SET open = ? WHERE id = ?", boolInt(open), settlementID)
}

// SettlementMembers returns all members of settlementID ordered by join date then character ID.
func (tx *Tx) SettlementMembers(settlementID int) ([]SettlementMember, error) {
	var members []SettlementMember
	err := tx.query(`SELECT sm.settlement_id, sm.character_id, c.name, c.slug, sm.joined, sm.provisional, COALESCE(sm.voting_for_id, 0)
		FROM settlement_members sm
		JOIN characters c ON c.id = sm.character_id
		WHERE sm.settlement_id = ?
		ORDER BY sm.joined, sm.character_id`,
		func(stmt *sqlite.Stmt) error {
			members = append(members, SettlementMember{
				SettlementID: stmt.ColumnInt(0),
				CharacterID:  stmt.ColumnInt(1),
				Name:         stmt.ColumnText(2),
				Slug:         stmt.ColumnText(3),
				Joined:       fromUnix(stmt.ColumnInt64(4)),
				Provisional:  stmt.ColumnBool(5),
				VotingForID:  stmt.ColumnInt(6),
			})
			return nil
		}, settlementID)
	return members, err
}

// ActiveSettlementMembers returns all players in settlementID who acted after
// since, ordered by name (case-insensitive).
// Coffee: queries/all_active_members.coffee
func (tx *Tx) ActiveSettlementMembers(settlementID int, since time.Time) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND settlement_id = ? AND last_action > ? ORDER BY name COLLATE NOCASE, id",
		settlementID, unix(since),
	)
}

// JoinSettlement adds characterID to settlementID and updates characters.
// Coffee: commands/join_settlement.coffee
func (tx *Tx) JoinSettlement(settlementID, characterID int, provisional bool, now time.Time) error {
	nowSec := unix(now)
	err := tx.exec(`INSERT INTO settlement_members (settlement_id, character_id, joined, provisional)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (settlement_id, character_id) DO UPDATE SET joined = excluded.joined, provisional = excluded.provisional`,
		settlementID, characterID, nowSec, boolInt(provisional))
	if err != nil {
		return err
	}
	return tx.exec(`UPDATE characters
		SET settlement_id = ?, settlement_joined = ?, settlement_provisional = ?
		WHERE id = ?`, settlementID, nowSec, boolInt(provisional), characterID)
}

// LeaveSettlement removes characterID from settlementID, clears any votes for them,
// and clears their settlement fields on characters.
// Coffee: commands/leave_settlement.coffee, commands/remove_from_settlement.coffee
func (tx *Tx) LeaveSettlement(settlementID, characterID int) error {
	if err := tx.exec(`UPDATE settlement_members SET voting_for_id = NULL WHERE settlement_id = ? AND voting_for_id = ?`,
		settlementID, characterID); err != nil {
		return err
	}
	if err := tx.exec(`DELETE FROM settlement_members WHERE settlement_id = ? AND character_id = ?`,
		settlementID, characterID); err != nil {
		return err
	}
	if err := tx.exec(`UPDATE settlements SET leader_id = NULL WHERE id = ? AND leader_id = ?`,
		settlementID, characterID); err != nil {
		return err
	}
	return tx.exec(`UPDATE characters
		SET settlement_id = NULL, settlement_joined = NULL, settlement_provisional = 0
		WHERE id = ? AND settlement_id = ?`, characterID, settlementID)
}

// VoteFor records voterID's vote for targetID (0 clears the vote).
// Coffee: commands/vote_for.coffee
func (tx *Tx) VoteFor(settlementID, voterID, targetID int) error {
	return tx.exec(`UPDATE settlement_members SET voting_for_id = ? WHERE settlement_id = ? AND character_id = ?`,
		nullableID(targetID), settlementID, voterID)
}

// PromoteMember clears provisional status for characterID in settlementID.
// Coffee: commands/promote.coffee
func (tx *Tx) PromoteMember(settlementID, characterID int) error {
	if err := tx.exec(`UPDATE settlement_members SET provisional = 0 WHERE settlement_id = ? AND character_id = ?`,
		settlementID, characterID); err != nil {
		return err
	}
	return tx.exec(`UPDATE characters SET settlement_provisional = 0 WHERE id = ? AND settlement_id = ?`,
		characterID, settlementID)
}

// SetSettlementLeader sets the settlement's leader (0 clears leader).
func (tx *Tx) SetSettlementLeader(settlementID, leaderID int) error {
	return tx.exec(`UPDATE settlements SET leader_id = ? WHERE id = ?`, nullableID(leaderID), settlementID)
}

// AddSettlementFavor increments a settlement's favor score.
// Coffee: commands/give/favor.coffee
func (tx *Tx) AddSettlementFavor(settlementID, delta int) error {
	return tx.exec(`UPDATE settlements SET favor = favor + ? WHERE id = ?`, delta, settlementID)
}

// DestroySettlement marks a settlement destroyed and disbands its members and tiles.
// Coffee: commands/destroy_building.coffee
func (tx *Tx) DestroySettlement(settlementID, destroyerID int, now time.Time) error {
	if err := tx.exec(`UPDATE settlements SET destroyed = ?, destroyer_id = ?, leader_id = NULL WHERE id = ?`,
		unix(now), nullableID(destroyerID), settlementID); err != nil {
		return err
	}
	if err := tx.exec(`DELETE FROM settlement_members WHERE settlement_id = ?`, settlementID); err != nil {
		return err
	}
	if err := tx.exec(`UPDATE characters SET settlement_id = NULL, settlement_joined = NULL, settlement_provisional = 0 WHERE settlement_id = ?`,
		settlementID); err != nil {
		return err
	}
	return tx.exec(`UPDATE tiles SET settlement_id = NULL WHERE settlement_id = ?`, settlementID)
}

// SettlementProfileUpdate holds the editable fields of a settlement profile.
// Coffee: commands/update_settlement_profile.coffee
type SettlementProfileUpdate struct {
	Name             string
	Description      string
	ImageURL         string
	Motto            string
	LeaderTitle      string
	MemberTitle      string
	ProvisionalTitle string
	WebsiteURL       string
	Open             bool
}

// UpdateSettlementProfile updates the editable fields of settlementID, returning
// ErrNameTaken if another settlement already uses u.Name (case-insensitively).
// Coffee: commands/update_settlement_profile.coffee
func (tx *Tx) UpdateSettlementProfile(settlementID int, u SettlementProfileUpdate) error {
	if _, taken, err := tx.queryInt64(
		`SELECT 1 FROM settlements WHERE name = ? COLLATE NOCASE AND id != ?`,
		u.Name, settlementID,
	); err != nil {
		return err
	} else if taken {
		return fmt.Errorf("settlement %q: %w", u.Name, ErrNameTaken)
	}
	return tx.exec(`UPDATE settlements
		SET name = ?, description = ?, image_url = ?, motto = ?,
			leader_title = ?, member_title = ?, provisional_title = ?,
			website_url = ?, open = ?
		WHERE id = ?`,
		u.Name, u.Description, u.ImageURL, u.Motto,
		u.LeaderTitle, u.MemberTitle, u.ProvisionalTitle,
		u.WebsiteURL, boolInt(u.Open), settlementID)
}

func (tx *Tx) manySettlements(query string, args ...any) ([]*Settlement, error) {
	var list []*Settlement
	err := tx.query(query, func(stmt *sqlite.Stmt) error {
		list = append(list, scanSettlement(stmt))
		return nil
	}, args...)
	return list, err
}

// RankFavorSettlements returns up to limit settlements with favor >= 1, highest favor first.
// Coffee: queries/rankings/favor.coffee
func (tx *Tx) RankFavorSettlements(limit int) ([]*Settlement, error) {
	return tx.manySettlements(
		"SELECT "+settlementColumns+" FROM settlements WHERE favor >= 1 ORDER BY favor DESC, founded ASC, id ASC LIMIT ?",
		limit,
	)
}

// RankOldestSettlements returns up to limit oldest settlements.
// Coffee: queries/rankings/oldtowns.coffee
func (tx *Tx) RankOldestSettlements(limit int) ([]*Settlement, error) {
	return tx.manySettlements(
		"SELECT "+settlementColumns+" FROM settlements ORDER BY founded ASC, id ASC LIMIT ?",
		limit,
	)
}

// RankNewestSettlements returns up to limit newest settlements.
// Coffee: queries/rankings/newtowns.coffee
func (tx *Tx) RankNewestSettlements(limit int) ([]*Settlement, error) {
	return tx.manySettlements(
		"SELECT "+settlementColumns+" FROM settlements ORDER BY founded DESC, id DESC LIMIT ?",
		limit,
	)
}

// RankBigtownSettlements returns up to limit non-destroyed settlements ordered by
// total membership count descending, then founded ascending.
// Coffee: queries/rankings/bigtowns.coffee
func (tx *Tx) RankBigtownSettlements(limit int) ([]*Settlement, error) {
	return tx.manySettlements(`SELECT s.id, s.slug, s.name, s.motto, s.open, s.description, s.website_url, s.image_url,
			s.x, s.y, s.region, s.radius, s.founded, s.destroyed, s.founder_id, s.leader_id, s.destroyer_id,
			s.leader_title, s.member_title, s.provisional_title, s.favor
		FROM settlements s
		LEFT JOIN (SELECT settlement_id, COUNT(*) AS pop FROM settlement_members GROUP BY settlement_id) m
			ON m.settlement_id = s.id
		WHERE s.destroyed IS NULL
		ORDER BY COALESCE(m.pop, 0) DESC, s.founded ASC, s.id ASC
		LIMIT ?`, limit)
}
