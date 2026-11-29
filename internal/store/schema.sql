-- Copyright (c) 2026 Michael D Henderson.
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- SQLite schema for Sjantolin, replacing the MongoDB collections
-- (characters, tiles, settlements, chat_messages, hits, sessions) plus
-- ticks for the built-in scheduler.
--
-- All timestamps are Unix seconds in UTC passed in from Go.
-- AP and AP recovery are stored in thousandths (ap_milli, recovery_milli) so
-- 10-minute AP recovery ticks stay exact and deterministic.
-- Tile overuse is stored in tenths (overuse_tenths) because daily field ticks
-- reduce overuse by 0.5.

PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS settlements (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    slug              TEXT    NOT NULL UNIQUE,
    name              TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    motto             TEXT    NOT NULL DEFAULT '',
    open              INTEGER NOT NULL DEFAULT 0 CHECK (open IN (0, 1)),
    description       TEXT    NOT NULL DEFAULT '',
    website_url       TEXT    NOT NULL DEFAULT '',
    image_url         TEXT    NOT NULL DEFAULT '',
    x                 INTEGER NOT NULL,
    y                 INTEGER NOT NULL,
    region            TEXT    NOT NULL DEFAULT '',
    radius            INTEGER NOT NULL DEFAULT 5,
    founded           INTEGER NOT NULL,
    destroyed         INTEGER,
    founder_id        INTEGER,
    leader_id         INTEGER,
    destroyer_id      INTEGER,
    leader_title      TEXT    NOT NULL DEFAULT 'Leader',
    member_title      TEXT    NOT NULL DEFAULT '',
    provisional_title TEXT    NOT NULL DEFAULT '',
    favor             INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS characters (
    id                     INTEGER PRIMARY KEY AUTOINCREMENT,
    is_creature            INTEGER NOT NULL DEFAULT 0 CHECK (is_creature IN (0, 1)),
    creature_type          TEXT    NOT NULL DEFAULT '',
    slug                   TEXT    NOT NULL DEFAULT '',
    name                   TEXT    NOT NULL,
    email                  TEXT    NOT NULL DEFAULT '',
    password_hash          TEXT    NOT NULL DEFAULT '',
    x                      INTEGER NOT NULL DEFAULT 0,
    y                      INTEGER NOT NULL DEFAULT 0,
    z                      INTEGER NOT NULL DEFAULT 0,
    hp                     INTEGER NOT NULL DEFAULT 50,
    hp_max                 INTEGER NOT NULL DEFAULT 50,
    ap_milli               INTEGER NOT NULL DEFAULT 100000,
    recovery_milli         INTEGER NOT NULL DEFAULT 3000,
    hunger                 INTEGER NOT NULL DEFAULT 12,
    last_action            INTEGER NOT NULL,
    last_death             INTEGER,
    last_revived           INTEGER NOT NULL,
    revivable_hp           INTEGER,
    created                INTEGER NOT NULL,
    level                  INTEGER NOT NULL DEFAULT 1,
    level_crafter          INTEGER NOT NULL DEFAULT 0,
    level_warrior          INTEGER NOT NULL DEFAULT 0,
    level_herbalist        INTEGER NOT NULL DEFAULT 0,
    level_wanderer         INTEGER NOT NULL DEFAULT 0,
    xp_crafter             INTEGER NOT NULL DEFAULT 0,
    xp_warrior             INTEGER NOT NULL DEFAULT 0,
    xp_herbalist           INTEGER NOT NULL DEFAULT 0,
    xp_wanderer            INTEGER NOT NULL DEFAULT 0,
    kills                  INTEGER NOT NULL DEFAULT 0,
    frags                  INTEGER NOT NULL DEFAULT 1,
    deaths                 INTEGER NOT NULL DEFAULT 0,
    revives                INTEGER NOT NULL DEFAULT 0,
    bio                    TEXT    NOT NULL DEFAULT '',
    image_url              TEXT    NOT NULL DEFAULT '',
    title                  TEXT    NOT NULL DEFAULT '',
    settlement_id          INTEGER REFERENCES settlements(id) ON DELETE SET NULL,
    settlement_joined      INTEGER,
    settlement_provisional INTEGER NOT NULL DEFAULT 0 CHECK (settlement_provisional IN (0, 1)),
    developer              INTEGER NOT NULL DEFAULT 0 CHECK (developer IN (0, 1)),
    banned                 INTEGER NOT NULL DEFAULT 0 CHECK (banned IN (0, 1))
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_characters_player_slug
    ON characters(slug) WHERE is_creature = 0;
CREATE UNIQUE INDEX IF NOT EXISTS idx_characters_player_name
    ON characters(name COLLATE NOCASE) WHERE is_creature = 0;
CREATE UNIQUE INDEX IF NOT EXISTS idx_characters_player_email
    ON characters(email COLLATE NOCASE) WHERE is_creature = 0;
CREATE INDEX IF NOT EXISTS idx_characters_coords
    ON characters(x, y, z);
CREATE INDEX IF NOT EXISTS idx_characters_settlement
    ON characters(settlement_id) WHERE settlement_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_characters_creatures
    ON characters(is_creature) WHERE is_creature = 1;

CREATE TABLE IF NOT EXISTS character_skills (
    character_id INTEGER NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    skill_id     TEXT    NOT NULL,
    PRIMARY KEY (character_id, skill_id)
);

CREATE TABLE IF NOT EXISTS character_items (
    character_id INTEGER NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    item_id      TEXT    NOT NULL,
    count        INTEGER NOT NULL CHECK (count > 0),
    PRIMARY KEY (character_id, item_id)
);

CREATE TABLE IF NOT EXISTS character_badges (
    character_id INTEGER NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    badge_id     TEXT    NOT NULL,
    granted_at   INTEGER NOT NULL,
    PRIMARY KEY (character_id, badge_id)
);

CREATE TABLE IF NOT EXISTS tiles (
    x              INTEGER NOT NULL,
    y              INTEGER NOT NULL,
    z              INTEGER NOT NULL DEFAULT 0,
    terrain        TEXT    NOT NULL,
    region         TEXT    NOT NULL DEFAULT '',
    building       TEXT    NOT NULL DEFAULT '',
    hp             INTEGER NOT NULL DEFAULT 0,
    hq             INTEGER NOT NULL DEFAULT 0 CHECK (hq IN (0, 1)),
    writing        TEXT    NOT NULL DEFAULT '',
    searches       INTEGER NOT NULL DEFAULT 0,
    overuse_tenths INTEGER NOT NULL DEFAULT 0,
    watered        INTEGER NOT NULL DEFAULT 0 CHECK (watered IN (0, 1)),
    settlement_id  INTEGER REFERENCES settlements(id) ON DELETE SET NULL,
    PRIMARY KEY (x, y, z)
);

CREATE INDEX IF NOT EXISTS idx_tiles_settlement
    ON tiles(settlement_id) WHERE settlement_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_tiles_building
    ON tiles(building) WHERE building <> '';
CREATE INDEX IF NOT EXISTS idx_tiles_region
    ON tiles(region) WHERE region <> '';

CREATE TABLE IF NOT EXISTS tile_items (
    x       INTEGER NOT NULL,
    y       INTEGER NOT NULL,
    z       INTEGER NOT NULL,
    item_id TEXT    NOT NULL,
    count   INTEGER NOT NULL CHECK (count > 0),
    PRIMARY KEY (x, y, z, item_id),
    FOREIGN KEY (x, y, z) REFERENCES tiles(x, y, z) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS settlement_members (
    settlement_id INTEGER NOT NULL REFERENCES settlements(id) ON DELETE CASCADE,
    character_id  INTEGER NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    joined        INTEGER NOT NULL,
    provisional   INTEGER NOT NULL DEFAULT 0 CHECK (provisional IN (0, 1)),
    voting_for_id INTEGER REFERENCES characters(id) ON DELETE SET NULL,
    PRIMARY KEY (settlement_id, character_id)
);

CREATE TABLE IF NOT EXISTS chat_messages (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    tx           TEXT    NOT NULL,
    type         TEXT    NOT NULL,
    sender_id    INTEGER,
    sender_name  TEXT    NOT NULL DEFAULT '',
    sender_slug  TEXT    NOT NULL DEFAULT '',
    recipient_id INTEGER,
    volume       TEXT    NOT NULL DEFAULT '',
    text         TEXT    NOT NULL DEFAULT '',
    sent         INTEGER NOT NULL,
    payload_json TEXT    NOT NULL DEFAULT '{}'
);

CREATE INDEX IF NOT EXISTS idx_chat_messages_recipient_sent
    ON chat_messages(recipient_id, sent DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_chat_messages_type_sent
    ON chat_messages(type, sent DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_chat_messages_tx
    ON chat_messages(tx);

CREATE TABLE IF NOT EXISTS hits (
    character_id INTEGER NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    ip           TEXT    NOT NULL,
    date_key     TEXT    NOT NULL,
    hits         INTEGER NOT NULL DEFAULT 1,
    last_access  INTEGER NOT NULL,
    PRIMARY KEY (character_id, ip, date_key)
);

CREATE INDEX IF NOT EXISTS idx_hits_ip
    ON hits(ip, last_access DESC);

CREATE TABLE IF NOT EXISTS sessions (
    token_hash   TEXT    PRIMARY KEY,
    character_id INTEGER NOT NULL REFERENCES characters(id) ON DELETE CASCADE,
    possessor_id INTEGER REFERENCES characters(id) ON DELETE SET NULL,
    developer    INTEGER NOT NULL DEFAULT 0 CHECK (developer IN (0, 1)),
    created      INTEGER NOT NULL,
    expires      INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_sessions_expires
    ON sessions(expires);

CREATE TABLE IF NOT EXISTS ticks (
    name     TEXT    PRIMARY KEY,
    last_run INTEGER NOT NULL
);
