// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"time"

	"zombiezen.com/go/sqlite"
)

// ChatMessage is a row in chat_messages.
// Coffee: commands/send_message_all.coffee
type ChatMessage struct {
	ID          int
	Tx          string
	Type        string
	SenderID    int
	SenderName  string
	SenderSlug  string
	RecipientID int
	Volume      string
	Text        string
	Sent        time.Time
	PayloadJSON string
}

// InsertMessage inserts a chat or event message row and returns its ID.
func (tx *Tx) InsertMessage(m ChatMessage) (int, error) {
	if m.PayloadJSON == "" {
		m.PayloadJSON = "{}"
	}
	err := tx.exec(`INSERT INTO chat_messages (
			tx, type, sender_id, sender_name, sender_slug,
			recipient_id, volume, text, sent, payload_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.Tx, m.Type, nullableID(m.SenderID), m.SenderName, m.SenderSlug,
		nullableID(m.RecipientID), m.Volume, m.Text, unix(m.Sent), m.PayloadJSON)
	if err != nil {
		return 0, err
	}
	return int(tx.conn.LastInsertRowID()), nil
}

// MessagesForRecipient returns paginated messages for recipientID (plus global
// broadcasts with NULL recipient_id), newest first.
// Coffee: queries/latest_chat_messages.coffee
func (tx *Tx) MessagesForRecipient(recipientID, offset, limit int) ([]ChatMessage, error) {
	var msgs []ChatMessage
	err := tx.query(`SELECT id, tx, type, COALESCE(sender_id, 0), sender_name, sender_slug,
			COALESCE(recipient_id, 0), volume, text, sent, payload_json
		FROM chat_messages
		WHERE recipient_id = ? OR recipient_id IS NULL
		ORDER BY sent DESC, id DESC
		LIMIT ? OFFSET ?`,
		func(stmt *sqlite.Stmt) error {
			msgs = append(msgs, ChatMessage{
				ID:          stmt.ColumnInt(0),
				Tx:          stmt.ColumnText(1),
				Type:        stmt.ColumnText(2),
				SenderID:    stmt.ColumnInt(3),
				SenderName:  stmt.ColumnText(4),
				SenderSlug:  stmt.ColumnText(5),
				RecipientID: stmt.ColumnInt(6),
				Volume:      stmt.ColumnText(7),
				Text:        stmt.ColumnText(8),
				Sent:        fromUnix(stmt.ColumnInt64(9)),
				PayloadJSON: stmt.ColumnText(10),
			})
			return nil
		}, recipientID, limit, offset)
	return msgs, err
}

// SettlementChatMessages returns paginated settlement-channel chat messages for
// settlementID (deduplicated via sender_id = recipient_id), newest first.
// Coffee: queries/latest_settlement_chat_messages.coffee
func (tx *Tx) SettlementChatMessages(settlementID, offset, limit int) ([]ChatMessage, error) {
	var msgs []ChatMessage
	err := tx.query(`SELECT id, tx, type, COALESCE(sender_id, 0), sender_name, sender_slug,
			COALESCE(recipient_id, 0), volume, text, sent, payload_json
		FROM chat_messages
		WHERE volume = 'settlement'
			AND sender_id IS NOT NULL
			AND sender_id = recipient_id
			AND json_extract(payload_json, '$.settlement_id') = ?
		ORDER BY sent DESC, id DESC
		LIMIT ? OFFSET ?`,
		func(stmt *sqlite.Stmt) error {
			msgs = append(msgs, ChatMessage{
				ID:          stmt.ColumnInt(0),
				Tx:          stmt.ColumnText(1),
				Type:        stmt.ColumnText(2),
				SenderID:    stmt.ColumnInt(3),
				SenderName:  stmt.ColumnText(4),
				SenderSlug:  stmt.ColumnText(5),
				RecipientID: stmt.ColumnInt(6),
				Volume:      stmt.ColumnText(7),
				Text:        stmt.ColumnText(8),
				Sent:        fromUnix(stmt.ColumnInt64(9)),
				PayloadJSON: stmt.ColumnText(10),
			})
			return nil
		}, settlementID, limit, offset)
	return msgs, err
}

// AllChatGroup is one aggregated social chat transmission for /manage/allchat.
// Coffee: apps/manage/routes/allchat.coffee
type AllChatGroup struct {
	Tx         string    `json:"_id"`
	SenderID   int       `json:"sender_id"`
	SenderName string    `json:"sender_name"`
	Sent       time.Time `json:"sent"`
	Text       string    `json:"text"`
	Volume     string    `json:"volume"`
	Recipients int       `json:"recipients"`
}

// AllSocialChatGroups returns paginated social chat messages grouped by tx, newest first.
// Coffee: apps/manage/routes/allchat.coffee
func (tx *Tx) AllSocialChatGroups(offset, limit int) ([]AllChatGroup, error) {
	var list []AllChatGroup
	err := tx.query(`SELECT tx,
			COALESCE(MIN(sender_id), 0),
			MIN(sender_name),
			MIN(sent),
			MIN(text),
			MIN(volume),
			COUNT(*)
		FROM chat_messages
		WHERE type = 'social'
		GROUP BY tx
		ORDER BY MIN(sent) DESC, MAX(id) DESC
		LIMIT ? OFFSET ?`,
		func(stmt *sqlite.Stmt) error {
			list = append(list, AllChatGroup{
				Tx:         stmt.ColumnText(0),
				SenderID:   stmt.ColumnInt(1),
				SenderName: stmt.ColumnText(2),
				Sent:       fromUnix(stmt.ColumnInt64(3)),
				Text:       stmt.ColumnText(4),
				Volume:     stmt.ColumnText(5),
				Recipients: stmt.ColumnInt(6),
			})
			return nil
		}, limit, offset)
	return list, err
}
