// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"fmt"
	"time"

	"zombiezen.com/go/sqlite"
)

// Character represents a player or wildlife creature row in characters.
// Coffee: commands/create_character.coffee, commands/create_creature.coffee
type Character struct {
	ID                    int
	IsCreature            bool
	CreatureType          string
	Slug                  string
	Name                  string
	Email                 string
	PasswordHash          string
	X, Y, Z               int
	HP                    int
	HPMax                 int
	APMilli               int // AP * 1000 (100000 == 100.0 AP)
	RecoveryMilli         int // AP/hr * 1000 (3000 == 3.0 AP/hr)
	Hunger                int
	LastAction            time.Time
	LastDeath             *time.Time
	LastRevived           time.Time
	RevivableHP           *int
	Created               time.Time
	Level                 int
	LevelCrafter          int
	LevelWarrior          int
	LevelHerbalist        int
	LevelWanderer         int
	XPCrafter             int
	XPWarrior             int
	XPHerbalist           int
	XPWanderer            int
	Kills                 int
	Frags                 int
	Deaths                int
	Revives               int
	Bio                   string
	ImageURL              string
	Title                 string
	SettlementID          int // 0 if unaffiliated
	SettlementJoined      *time.Time
	SettlementProvisional bool
	Developer             bool
	Banned                bool
}

// AP returns the character's AP as a floating-point value.
func (c *Character) AP() float64 {
	return float64(c.APMilli) / 1000.0
}

// NewCharacter holds the inputs required to register a player character.
type NewCharacter struct {
	Slug                  string
	Name                  string
	Email                 string
	PasswordHash          string
	X, Y, Z               int
	SettlementID          int
	SettlementProvisional bool
	Now                   time.Time
}

// NewCreature holds the inputs required to spawn a wildlife creature.
type NewCreature struct {
	CreatureType string
	Name         string
	X, Y, Z      int
	HP           int
	Now          time.Time
}

// ItemStack is one item and count in a character or tile inventory.
type ItemStack struct {
	ItemID string
	Count  int
}

// BadgeGrant is a badge awarded to a character.
type BadgeGrant struct {
	BadgeID   string
	GrantedAt time.Time
}

const characterColumns = `id, is_creature, creature_type, slug, name, email, password_hash,
	x, y, z, hp, hp_max, ap_milli, recovery_milli, hunger,
	last_action, last_death, last_revived, revivable_hp, created,
	level, level_crafter, level_warrior, level_herbalist, level_wanderer,
	xp_crafter, xp_warrior, xp_herbalist, xp_wanderer,
	kills, frags, deaths, revives, bio, image_url, title,
	settlement_id, settlement_joined, settlement_provisional, developer, banned`

func scanCharacter(stmt *sqlite.Stmt) *Character {
	return &Character{
		ID:                    stmt.ColumnInt(0),
		IsCreature:            stmt.ColumnBool(1),
		CreatureType:          stmt.ColumnText(2),
		Slug:                  stmt.ColumnText(3),
		Name:                  stmt.ColumnText(4),
		Email:                 stmt.ColumnText(5),
		PasswordHash:          stmt.ColumnText(6),
		X:                     stmt.ColumnInt(7),
		Y:                     stmt.ColumnInt(8),
		Z:                     stmt.ColumnInt(9),
		HP:                    stmt.ColumnInt(10),
		HPMax:                 stmt.ColumnInt(11),
		APMilli:               stmt.ColumnInt(12),
		RecoveryMilli:         stmt.ColumnInt(13),
		Hunger:                stmt.ColumnInt(14),
		LastAction:            fromUnix(stmt.ColumnInt64(15)),
		LastDeath:             fromNullableUnix(stmt, 16),
		LastRevived:           fromUnix(stmt.ColumnInt64(17)),
		RevivableHP:           fromNullableInt(stmt, 18),
		Created:               fromUnix(stmt.ColumnInt64(19)),
		Level:                 stmt.ColumnInt(20),
		LevelCrafter:          stmt.ColumnInt(21),
		LevelWarrior:          stmt.ColumnInt(22),
		LevelHerbalist:        stmt.ColumnInt(23),
		LevelWanderer:         stmt.ColumnInt(24),
		XPCrafter:             stmt.ColumnInt(25),
		XPWarrior:             stmt.ColumnInt(26),
		XPHerbalist:           stmt.ColumnInt(27),
		XPWanderer:            stmt.ColumnInt(28),
		Kills:                 stmt.ColumnInt(29),
		Frags:                 stmt.ColumnInt(30),
		Deaths:                stmt.ColumnInt(31),
		Revives:               stmt.ColumnInt(32),
		Bio:                   stmt.ColumnText(33),
		ImageURL:              stmt.ColumnText(34),
		Title:                 stmt.ColumnText(35),
		SettlementID:          stmt.ColumnInt(36),
		SettlementJoined:      fromNullableUnix(stmt, 37),
		SettlementProvisional: stmt.ColumnBool(38),
		Developer:             stmt.ColumnBool(39),
		Banned:                stmt.ColumnBool(40),
	}
}

func (tx *Tx) oneCharacter(query string, args ...any) (*Character, error) {
	var c *Character
	err := tx.query(query, func(stmt *sqlite.Stmt) error {
		c = scanCharacter(stmt)
		return nil
	}, args...)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, fmt.Errorf("character: %w", ErrNotFound)
	}
	return c, nil
}

func (tx *Tx) manyCharacters(query string, args ...any) ([]*Character, error) {
	var list []*Character
	err := tx.query(query, func(stmt *sqlite.Stmt) error {
		list = append(list, scanCharacter(stmt))
		return nil
	}, args...)
	return list, err
}

// CreateCharacter inserts a new player character and returns its ID.
// Coffee: commands/create_character.coffee
func (tx *Tx) CreateCharacter(n NewCharacter) (int, error) {
	if _, taken, err := tx.queryInt64(
		`SELECT 1 FROM characters WHERE is_creature = 0 AND (name = ? COLLATE NOCASE OR slug = ?)`,
		n.Name, n.Slug,
	); err != nil {
		return 0, err
	} else if taken {
		return 0, fmt.Errorf("character %q: %w", n.Name, ErrNameTaken)
	}
	if _, taken, err := tx.queryInt64(
		`SELECT 1 FROM characters WHERE is_creature = 0 AND email = ? COLLATE NOCASE`,
		n.Email,
	); err != nil {
		return 0, err
	} else if taken {
		return 0, fmt.Errorf("email %q: %w", n.Email, ErrEmailTaken)
	}

	nowSec := unix(n.Now)
	var joined any
	if n.SettlementID != 0 {
		joined = nowSec
	}
	err := tx.exec(`INSERT INTO characters (
			is_creature, slug, name, email, password_hash,
			x, y, z, last_action, last_revived, created,
			settlement_id, settlement_joined, settlement_provisional
		) VALUES (0, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.Slug, n.Name, n.Email, n.PasswordHash,
		n.X, n.Y, n.Z, nowSec, nowSec, nowSec,
		nullableID(n.SettlementID), joined, boolInt(n.SettlementProvisional),
	)
	if err != nil {
		return 0, err
	}
	return int(tx.conn.LastInsertRowID()), nil
}

// CreateCreature inserts a new wildlife creature and returns its ID.
// Coffee: commands/create_creature.coffee
func (tx *Tx) CreateCreature(n NewCreature) (int, error) {
	nowSec := unix(n.Now)
	err := tx.exec(`INSERT INTO characters (
			is_creature, creature_type, name, x, y, z, hp, hp_max,
			last_action, last_revived, created
		) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.CreatureType, n.Name, n.X, n.Y, n.Z, n.HP, n.HP,
		nowSec, nowSec, nowSec,
	)
	if err != nil {
		return 0, err
	}
	return int(tx.conn.LastInsertRowID()), nil
}

// CharacterByID returns the character (player or creature) with id, or ErrNotFound.
// Coffee: queries/get_character.coffee
func (tx *Tx) CharacterByID(id int) (*Character, error) {
	return tx.oneCharacter("SELECT "+characterColumns+" FROM characters WHERE id = ?", id)
}

// CharacterBySlug returns the player with slug, or ErrNotFound.
// Coffee: queries/get_character_by_slug.coffee
func (tx *Tx) CharacterBySlug(slug string) (*Character, error) {
	return tx.oneCharacter("SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND slug = ?", slug)
}

// CharacterByName returns the player with name (case-insensitive), or ErrNotFound.
// Coffee: queries/get_character_by_name.coffee
func (tx *Tx) CharacterByName(name string) (*Character, error) {
	return tx.oneCharacter("SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND name = ? COLLATE NOCASE", name)
}

// CharacterByEmail returns the player with email (case-insensitive), or ErrNotFound.
// Coffee: queries/get_character_by_email.coffee
func (tx *Tx) CharacterByEmail(email string) (*Character, error) {
	return tx.oneCharacter("SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND email = ? COLLATE NOCASE", email)
}

// CharactersAt returns all characters (players and creatures) at (x, y, z) ordered by ID.
func (tx *Tx) CharactersAt(x, y, z int) ([]*Character, error) {
	return tx.manyCharacters("SELECT "+characterColumns+" FROM characters WHERE x = ? AND y = ? AND z = ? ORDER BY id", x, y, z)
}

// CharactersInRect returns all characters (players and creatures) on floor z
// with x in [minX, maxX] and y in [minY, maxY], ordered by ID.
func (tx *Tx) CharactersInRect(minX, maxX, minY, maxY, z int) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE z = ? AND x BETWEEN ? AND ? AND y BETWEEN ? AND ? ORDER BY id",
		z, minX, maxX, minY, maxY,
	)
}

// DazedPlayersInSettlement returns all players in settlementID with HP <= 0,
// ordered by name (case-insensitive).
// Coffee: queries/dazed_players_in_settlement.coffee
func (tx *Tx) DazedPlayersInSettlement(settlementID int) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND settlement_id = ? AND hp <= 0 ORDER BY name COLLATE NOCASE, id",
		settlementID,
	)
}

// AllPlayers returns all non-creature characters ordered by ID.
// Coffee: queries/all_players.coffee
func (tx *Tx) AllPlayers() ([]*Character, error) {
	return tx.manyCharacters("SELECT " + characterColumns + " FROM characters WHERE is_creature = 0 ORDER BY id")
}

// ActivePlayers returns all non-creature players who acted after since, newest first.
// Coffee: queries/all_active_players.coffee
func (tx *Tx) ActivePlayers(since time.Time) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND last_action > ? ORDER BY last_action DESC, id DESC",
		unix(since),
	)
}

// AllCreatures returns all wildlife creature rows ordered by ID.
func (tx *Tx) AllCreatures() ([]*Character, error) {
	return tx.manyCharacters("SELECT " + characterColumns + " FROM characters WHERE is_creature = 1 ORDER BY id")
}

// PlayersBelowAP returns all non-creature players with ap_milli < maxAPMilli, ordered by ID.
// Coffee: bin/tick_ap/recover_ap
func (tx *Tx) PlayersBelowAP(maxAPMilli int) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND ap_milli < ? ORDER BY id",
		maxAPMilli,
	)
}

// LivingPlayers returns all non-creature players with hp > 0, ordered by ID.
// Coffee: bin/tick_hourly/drown
func (tx *Tx) LivingPlayers() ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT " + characterColumns + " FROM characters WHERE is_creature = 0 AND hp > 0 ORDER BY id",
	)
}

// ActiveLivingPlayers returns all non-creature players with hp > 0 who acted
// after since, ordered by ID.
// Coffee: bin/tick_day/hunger
func (tx *Tx) ActiveLivingPlayers(since time.Time) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND hp > 0 AND last_action > ? ORDER BY id",
		unix(since),
	)
}

// ProvisionalMembersJoinedBy returns all provisional settlement players who
// joined at or before cutoff, ordered by ID.
// Coffee: bin/tick_hourly/check_settlement_membership
func (tx *Tx) ProvisionalMembersJoinedBy(cutoff time.Time) ([]*Character, error) {
	return tx.manyCharacters(
		`SELECT `+characterColumns+` FROM characters
		WHERE is_creature = 0 AND settlement_id IS NOT NULL AND settlement_provisional = 1 AND settlement_joined <= ?
		ORDER BY id`,
		unix(cutoff),
	)
}

// ApplyHungerLoss subtracts hungerLost, hpLost, and hpMaxLost from a character.
// Coffee: bin/tick_day/hunger
func (tx *Tx) ApplyHungerLoss(id, hungerLost, hpLost, hpMaxLost int) error {
	return tx.exec(
		"UPDATE characters SET hunger = hunger - ?, hp = hp - ?, hp_max = hp_max - ? WHERE id = ?",
		hungerLost, hpLost, hpMaxLost, id,
	)
}

// UpdateCharacterPos moves a character to (x, y, z).
// Coffee: commands/teleport.coffee
func (tx *Tx) UpdateCharacterPos(id, x, y, z int) error {
	return tx.exec("UPDATE characters SET x = ?, y = ?, z = ? WHERE id = ?", x, y, z, id)
}

// UpdateCharacterPosAndRecovery moves a character to (x, y, z) and updates recovery_milli.
// Coffee: commands/teleport.coffee
func (tx *Tx) UpdateCharacterPosAndRecovery(id, x, y, z, recoveryMilli int) error {
	return tx.exec("UPDATE characters SET x = ?, y = ?, z = ?, recovery_milli = ? WHERE id = ?",
		x, y, z, recoveryMilli, id)
}

// UpdateCharacterRecovery sets a character's recovery_milli.
func (tx *Tx) UpdateCharacterRecovery(id, recoveryMilli int) error {
	return tx.exec("UPDATE characters SET recovery_milli = ? WHERE id = ?", recoveryMilli, id)
}

// ChangeAP adjusts a character's AP by deltaMilli, clamping to [minMilli, maxMilli],
// and optionally updates last_action when touchAction is non-nil.
// Coffee: commands/charge_ap.coffee
func (tx *Tx) ChangeAP(id, deltaMilli, minMilli, maxMilli int, touchAction *time.Time) error {
	if touchAction != nil {
		return tx.exec(`UPDATE characters
			SET ap_milli = MIN(?, MAX(?, ap_milli + ?)), last_action = ?
			WHERE id = ?`, maxMilli, minMilli, deltaMilli, unix(*touchAction), id)
	}
	return tx.exec(`UPDATE characters
		SET ap_milli = MIN(?, MAX(?, ap_milli + ?))
		WHERE id = ?`, maxMilli, minMilli, deltaMilli, id)
}

// SetCharacterDeveloper toggles developer/admin status.
func (tx *Tx) SetCharacterDeveloper(id int, dev bool) error {
	return tx.exec("UPDATE characters SET developer = ? WHERE id = ?", boolInt(dev), id)
}

// SetCharacterBanned toggles banned status.
func (tx *Tx) SetCharacterBanned(id int, banned bool) error {
	return tx.exec("UPDATE characters SET banned = ? WHERE id = ?", boolInt(banned), id)
}

// SetCharacterHP sets a character's HP directly and optionally updates last_death
// when deathTime is non-nil.
// Coffee: commands/update_character_hp.coffee
func (tx *Tx) SetCharacterHP(id, hp int, deathTime *time.Time) error {
	if deathTime != nil {
		return tx.exec("UPDATE characters SET hp = ?, last_death = ? WHERE id = ?", hp, unix(*deathTime), id)
	}
	return tx.exec("UPDATE characters SET hp = ? WHERE id = ?", hp, id)
}

// SetCharacterRevivable marks a dazed character as recovering with hp.
// Coffee: commands/use/revive.coffee
func (tx *Tx) SetCharacterRevivable(id, hp int) error {
	return tx.exec("UPDATE characters SET revivable_hp = ? WHERE id = ?", hp, id)
}

// ClearCharacterRevivable clears a character's recovering state.
// Coffee: data/actions/revive_self.coffee
func (tx *Tx) ClearCharacterRevivable(id int) error {
	return tx.exec("UPDATE characters SET revivable_hp = NULL WHERE id = ?", id)
}

// UpdateCharacterHP updates hp, recording last_death and incrementing deaths
// when transitioning from >0 to <=0, or clearing revivable_hp when >0.
// Coffee: commands/update_character_hp.coffee
func (tx *Tx) UpdateCharacterHP(id, oldHP, newHP int, now time.Time) error {
	if newHP < 0 {
		newHP = 0
	}
	if oldHP > 0 && newHP <= 0 {
		return tx.exec("UPDATE characters SET hp = ?, last_death = ?, deaths = deaths + 1 WHERE id = ?",
			newHP, unix(now), id)
	}
	if newHP > 0 {
		return tx.exec("UPDATE characters SET hp = ?, revivable_hp = NULL WHERE id = ?", newHP, id)
	}
	return tx.exec("UPDATE characters SET hp = ? WHERE id = ?", newHP, id)
}

// ReviveCharacter restores a dazed character to hp, updates last_revived, and clears revivable_hp.
// Coffee: data/actions/revive_self.coffee
func (tx *Tx) ReviveCharacter(id, hp int, now time.Time) error {
	return tx.exec("UPDATE characters SET hp = ?, last_revived = ?, revivable_hp = NULL WHERE id = ?",
		hp, unix(now), id)
}

// AddCharacterKillsAndFrags increments kills and frags (frags may be negative).
// Coffee: commands/attack.coffee
func (tx *Tx) AddCharacterKillsAndFrags(id, killsDelta, fragsDelta int) error {
	return tx.exec("UPDATE characters SET kills = kills + ?, frags = frags + ? WHERE id = ?",
		killsDelta, fragsDelta, id)
}

// IncrementCharacterRevives increments a healer's revives counter by 1.
// Coffee: commands/use/revive.coffee
func (tx *Tx) IncrementCharacterRevives(id int) error {
	return tx.exec("UPDATE characters SET revives = revives + 1 WHERE id = ?", id)
}

// UpdateCharacterFood updates hp_max and hunger after eating food.
// Coffee: commands/use/food.coffee
func (tx *Tx) UpdateCharacterFood(id, hpMax, hunger int) error {
	return tx.exec("UPDATE characters SET hp_max = ?, hunger = ? WHERE id = ?", hpMax, hunger, id)
}

// SetCharacterPassword updates a player's bcrypt password hash.
// Coffee: commands/change_password.coffee
func (tx *Tx) SetCharacterPassword(id int, hash string) error {
	return tx.exec("UPDATE characters SET password_hash = ? WHERE id = ?", hash, id)
}

// UpdateCharacterProfile updates bio, image_url, and title badge.
// Coffee: commands/update_profile.coffee
func (tx *Tx) UpdateCharacterProfile(id int, bio, imageURL, title string) error {
	return tx.exec("UPDATE characters SET bio = ?, image_url = ?, title = ? WHERE id = ?", bio, imageURL, title, id)
}

// UpdateCharacterEmail updates a player's email address, returning ErrEmailTaken
// if another player already uses email (case-insensitively).
// Coffee: commands/update_profile.coffee
func (tx *Tx) UpdateCharacterEmail(id int, email string) error {
	if _, taken, err := tx.queryInt64(
		`SELECT 1 FROM characters WHERE is_creature = 0 AND email = ? COLLATE NOCASE AND id != ?`,
		email, id,
	); err != nil {
		return err
	} else if taken {
		return fmt.Errorf("email %q: %w", email, ErrEmailTaken)
	}
	return tx.exec("UPDATE characters SET email = ? WHERE id = ?", email, id)
}

// SetCharacterAP sets a character's AP directly in thousandths.
// Coffee: apps/game/routes/dev.coffee
func (tx *Tx) SetCharacterAP(id, apMilli int) error {
	return tx.exec("UPDATE characters SET ap_milli = ? WHERE id = ?", apMilli, id)
}

// GiveXP increments one of the four XP columns ("crafter", "warrior", "herbalist", "wanderer").
// Coffee: commands/give/xp.coffee
func (tx *Tx) GiveXP(id int, category string, delta int) error {
	var col string
	switch category {
	case "crafter":
		col = "xp_crafter"
	case "warrior":
		col = "xp_warrior"
	case "herbalist":
		col = "xp_herbalist"
	case "wanderer":
		col = "xp_wanderer"
	default:
		return fmt.Errorf("%q: %w", category, ErrBadXPType)
	}
	return tx.exec("UPDATE characters SET "+col+" = "+col+" + ? WHERE id = ?", delta, id)
}

// ApplySkillChange updates overall level, tree level, and tree XP when buying or selling a skill.
// Coffee: commands/buy_skill.coffee, commands/sell_skill.coffee
func (tx *Tx) ApplySkillChange(id int, treeID string, levelDelta, xpDelta int) error {
	var levelCol, xpCol string
	switch treeID {
	case "crafter":
		levelCol, xpCol = "level_crafter", "xp_crafter"
	case "warrior":
		levelCol, xpCol = "level_warrior", "xp_warrior"
	case "herbalist":
		levelCol, xpCol = "level_herbalist", "xp_herbalist"
	case "wanderer":
		levelCol, xpCol = "level_wanderer", "xp_wanderer"
	default:
		return fmt.Errorf("%q: %w", treeID, ErrBadXPType)
	}
	return tx.exec(
		"UPDATE characters SET level = level + ?, "+levelCol+" = "+levelCol+" + ?, "+xpCol+" = "+xpCol+" + ? WHERE id = ?",
		levelDelta, levelDelta, xpDelta, id,
	)
}

// AddSkill grants skillID to characterID (idempotent).
func (tx *Tx) AddSkill(characterID int, skillID string) error {
	return tx.exec("INSERT OR IGNORE INTO character_skills (character_id, skill_id) VALUES (?, ?)", characterID, skillID)
}

// RemoveSkill removes skillID from characterID.
func (tx *Tx) RemoveSkill(characterID int, skillID string) error {
	return tx.exec("DELETE FROM character_skills WHERE character_id = ? AND skill_id = ?", characterID, skillID)
}

// CharacterSkills returns the sorted skill IDs owned by characterID.
func (tx *Tx) CharacterSkills(characterID int) ([]string, error) {
	var skills []string
	err := tx.query("SELECT skill_id FROM character_skills WHERE character_id = ? ORDER BY skill_id",
		func(stmt *sqlite.Stmt) error {
			skills = append(skills, stmt.ColumnText(0))
			return nil
		}, characterID)
	return skills, err
}

// AddCharacterItem adds count (> 0) of itemID to characterID's inventory.
// Coffee: commands/give/items.coffee
func (tx *Tx) AddCharacterItem(characterID int, itemID string, count int) error {
	if count <= 0 {
		return nil
	}
	return tx.exec(`INSERT INTO character_items (character_id, item_id, count) VALUES (?, ?, ?)
		ON CONFLICT (character_id, item_id) DO UPDATE SET count = count + excluded.count`,
		characterID, itemID, count)
}

// RemoveCharacterItem subtracts count (> 0) of itemID from characterID's inventory,
// deleting the row when the remaining count reaches zero.
// Coffee: commands/remove_item.coffee
func (tx *Tx) RemoveCharacterItem(characterID int, itemID string, count int) error {
	if count <= 0 {
		return nil
	}
	cur, ok, err := tx.queryInt64("SELECT count FROM character_items WHERE character_id = ? AND item_id = ?", characterID, itemID)
	if err != nil || !ok {
		return err
	}
	if int(cur) <= count {
		return tx.exec("DELETE FROM character_items WHERE character_id = ? AND item_id = ?", characterID, itemID)
	}
	return tx.exec("UPDATE character_items SET count = count - ? WHERE character_id = ? AND item_id = ?", count, characterID, itemID)
}

// CharacterItems returns all item stacks carried by characterID ordered by item ID.
func (tx *Tx) CharacterItems(characterID int) ([]ItemStack, error) {
	var items []ItemStack
	err := tx.query("SELECT item_id, count FROM character_items WHERE character_id = ? ORDER BY item_id",
		func(stmt *sqlite.Stmt) error {
			items = append(items, ItemStack{
				ItemID: stmt.ColumnText(0),
				Count:  stmt.ColumnInt(1),
			})
			return nil
		}, characterID)
	return items, err
}

// GrantBadge awards badgeID to characterID (idempotent).
// Coffee: commands/grant_badge.coffee
func (tx *Tx) GrantBadge(characterID int, badgeID string, now time.Time) error {
	return tx.exec(`INSERT OR IGNORE INTO character_badges (character_id, badge_id, granted_at)
		VALUES (?, ?, ?)`, characterID, badgeID, unix(now))
}

// CharacterBadges returns all badges held by characterID ordered by badge ID.
func (tx *Tx) CharacterBadges(characterID int) ([]BadgeGrant, error) {
	var badges []BadgeGrant
	err := tx.query("SELECT badge_id, granted_at FROM character_badges WHERE character_id = ? ORDER BY badge_id",
		func(stmt *sqlite.Stmt) error {
			badges = append(badges, BadgeGrant{
				BadgeID:   stmt.ColumnText(0),
				GrantedAt: fromUnix(stmt.ColumnInt64(1)),
			})
			return nil
		}, characterID)
	return badges, err
}

// CountTotalPlayers returns the number of registered player accounts.
// Coffee: queries/count_total_characters.coffee
func (tx *Tx) CountTotalPlayers() (int, error) {
	n, _, err := tx.queryInt64("SELECT COUNT(*) FROM characters WHERE is_creature = 0")
	return int(n), err
}

// CountActivePlayers returns the number of non-banned players who acted after cutoff.
// Coffee: queries/count_active_characters.coffee
func (tx *Tx) CountActivePlayers(since time.Time) (int, error) {
	n, _, err := tx.queryInt64("SELECT COUNT(*) FROM characters WHERE is_creature = 0 AND banned = 0 AND last_action > ?", unix(since))
	return int(n), err
}

// CountActiveUnincorporatedPlayers returns the number of players without a settlement
// who acted after since.
// Coffee: queries/count_active_unincorporated_characters.coffee
func (tx *Tx) CountActiveUnincorporatedPlayers(since time.Time) (int, error) {
	n, _, err := tx.queryInt64("SELECT COUNT(*) FROM characters WHERE is_creature = 0 AND settlement_id IS NULL AND last_action > ?", unix(since))
	return int(n), err
}

// NewestActivePlayers returns up to limit newest players who either acted after
// since or still have HP > 0.
// Coffee: queries/rankings/younguns.coffee
func (tx *Tx) NewestActivePlayers(since time.Time, limit int) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND (last_action > ? OR hp > 0) ORDER BY created DESC, id DESC LIMIT ?",
		unix(since), limit,
	)
}

// RankActivePlayers returns all non-banned players who acted after since, most recent first.
// Coffee: queries/rankings/active.coffee
func (tx *Tx) RankActivePlayers(since time.Time) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND banned = 0 AND last_action > ? ORDER BY last_action DESC, id DESC",
		unix(since),
	)
}

// RankAlivePlayers returns all living players ordered by HP desc, AP desc.
// Coffee: queries/rankings/alive.coffee
func (tx *Tx) RankAlivePlayers() ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT " + characterColumns + " FROM characters WHERE is_creature = 0 AND hp > 0 ORDER BY hp DESC, ap_milli DESC, id ASC",
	)
}

// RankInactivePlayers returns all players whose last_action is at or before since, most recent first.
// Coffee: queries/rankings/inactive.coffee
func (tx *Tx) RankInactivePlayers(since time.Time) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND last_action <= ? ORDER BY last_action DESC, id DESC",
		unix(since),
	)
}

// RankFragsPlayers returns up to limit active-or-living players with frags > 0.
// Coffee: queries/rankings/frags.coffee
func (tx *Tx) RankFragsPlayers(since time.Time, limit int) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND frags > 0 AND (last_action > ? OR hp > 0) ORDER BY frags DESC, kills DESC, deaths ASC, created ASC, id ASC LIMIT ?",
		unix(since), limit,
	)
}

// RankKillsPlayers returns up to limit active-or-living players with kills > 0.
// Coffee: queries/rankings/kills.coffee
func (tx *Tx) RankKillsPlayers(since time.Time, limit int) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND kills > 0 AND (last_action > ? OR hp > 0) ORDER BY kills DESC, frags DESC, deaths ASC, created ASC, id ASC LIMIT ?",
		unix(since), limit,
	)
}

// RankDeathsPlayers returns up to limit active-or-living players with deaths > 0.
// Coffee: queries/rankings/deaths.coffee
func (tx *Tx) RankDeathsPlayers(since time.Time, limit int) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND deaths > 0 AND (last_action > ? OR hp > 0) ORDER BY deaths DESC, frags DESC, created ASC, id ASC LIMIT ?",
		unix(since), limit,
	)
}

// RankRevivesPlayers returns up to limit active-or-living players with revives > 0.
// Coffee: queries/rankings/revives.coffee
func (tx *Tx) RankRevivesPlayers(since time.Time, limit int) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND revives > 0 AND (last_action > ? OR hp > 0) ORDER BY revives DESC, frags DESC, created ASC, id ASC LIMIT ?",
		unix(since), limit,
	)
}

// RankOldiesPlayers returns up to limit oldest active-or-living players.
// Coffee: queries/rankings/oldies.coffee
func (tx *Tx) RankOldiesPlayers(since time.Time, limit int) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND (last_action > ? OR hp > 0) ORDER BY created ASC, id ASC LIMIT ?",
		unix(since), limit,
	)
}

// RankSurvivalPlayers returns up to limit longest-surviving living players.
// Coffee: queries/rankings/survival.coffee
func (tx *Tx) RankSurvivalPlayers(limit int) ([]*Character, error) {
	return tx.manyCharacters(
		"SELECT "+characterColumns+" FROM characters WHERE is_creature = 0 AND hp > 0 ORDER BY last_revived ASC, created ASC, id ASC LIMIT ?",
		limit,
	)
}

// DeleteCharacter removes a character or creature row (cascading skills, items, badges, sessions).
// Coffee: commands/remove_player.coffee, commands/remove_creature.coffee
func (tx *Tx) DeleteCharacter(id int) error {
	return tx.exec("DELETE FROM characters WHERE id = ?", id)
}

// RemovePlayer completely deletes a player character, clearing leadership,
// settlement membership, chat messages sent or received, and the character row.
//
// Sessions where a developer is possessing the player return to the
// developer's own character instead of being deleted by the cascade, and
// sessions where the player is possessing someone else are deleted rather
// than left logged in as the possessed character.
//
// Coffee: commands/remove_player.coffee
func (tx *Tx) RemovePlayer(id int) error {
	if err := tx.exec(`UPDATE sessions SET character_id = possessor_id, possessor_id = NULL
		WHERE character_id = ? AND possessor_id IS NOT NULL`, id); err != nil {
		return err
	}
	if err := tx.exec("DELETE FROM sessions WHERE possessor_id = ?", id); err != nil {
		return err
	}
	if err := tx.exec("UPDATE settlements SET leader_id = NULL WHERE leader_id = ?", id); err != nil {
		return err
	}
	if err := tx.exec("DELETE FROM chat_messages WHERE sender_id = ? OR recipient_id = ?", id, id); err != nil {
		return err
	}
	return tx.exec("DELETE FROM characters WHERE id = ?", id)
}
