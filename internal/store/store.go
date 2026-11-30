// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package store owns the SQLite database. All SQL lives here; every query is
// parameterised, and the rest of the program sees typed rows and named methods.
//
// It replaces db.coffee and MongoDB collections (characters, tiles,
// settlements, chat_messages, hits, sessions). All access runs inside
// Store.View (read snapshot) or Store.Update (serialised writer transaction).
package store

import (
	"context"
	_ "embed"
	"fmt"
	"sync"
	"time"

	"github.com/playbymail/sjantolin/internal/cerrs"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

const (
	// ErrNotFound is returned when the requested row does not exist.
	ErrNotFound = cerrs.Error("not found")
	// ErrNameTaken is returned when a character or settlement name/slug is already in use.
	ErrNameTaken = cerrs.Error("name taken")
	// ErrEmailTaken is returned when an email address is already registered.
	ErrEmailTaken = cerrs.Error("email taken")
	// ErrBadXPType is returned when GiveXP receives an unknown XP category.
	ErrBadXPType = cerrs.Error("bad xp category")
)

//go:embed schema.sql
var schemaSQL string

// Memory is the path of an ephemeral in-memory SQLite database.
const Memory = ":memory:"

// Store is an open SQLite database.
type Store struct {
	pool   *sqlitex.Pool
	writer sync.Mutex
}

// Open opens the SQLite database at path, creating it if it does not exist.
// Call InitSchema to apply the tables and indexes.
//
// Passing Memory opens a single-connection in-memory database suitable for
// unit tests and scripted runs.
func Open(path string) (*Store, error) {
	size, uri := 0, path
	if path == Memory {
		size, uri = 1, "file::memory:"
	}
	pool, err := sqlitex.NewPool(uri, sqlitex.PoolOptions{
		PoolSize: size,
		PrepareConn: func(conn *sqlite.Conn) error {
			return sqlitex.ExecuteTransient(conn, "PRAGMA foreign_keys = ON", nil)
		},
	})
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return &Store{pool: pool}, nil
}

// Backup writes a copy of the database to a new file at path, with SQLite's
// VACUUM INTO. The copy is one consistent snapshot, taken without stopping
// the server: it does not wait for writers, and they do not wait for it.
// Copying the database file instead can catch it between the main file and
// its write-ahead log. path must not exist, or must be an empty file, and
// its directory must exist.
func (s *Store) Backup(ctx context.Context, path string) error {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return err
	}
	defer s.pool.Put(conn)
	if err := sqlitex.Execute(conn, "VACUUM INTO ?", &sqlitex.ExecOptions{Args: []any{path}}); err != nil {
		return fmt.Errorf("back up to %s: %w", path, err)
	}
	return nil
}

// Close closes the database pool and waits for open transactions to finish.
func (s *Store) Close() error {
	return s.pool.Close()
}

// InitSchema creates any missing tables and indexes. It is safe to repeat on
// an existing database.
func (s *Store) InitSchema(ctx context.Context) error {
	s.writer.Lock()
	defer s.writer.Unlock()

	conn, err := s.pool.Take(ctx)
	if err != nil {
		return err
	}
	defer s.pool.Put(conn)
	if err := sqlitex.ExecuteScript(conn, schemaSQL, nil); err != nil {
		return fmt.Errorf("apply schema: %w", err)
	}
	return nil
}

// Tx is an open transaction whose methods run SQL queries.
// A Tx is valid only inside the callback passed to View or Update.
type Tx struct {
	conn *sqlite.Conn
}

// View runs fn in a read-only snapshot transaction without blocking on writers.
func (s *Store) View(ctx context.Context, fn func(tx *Tx) error) (err error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return err
	}
	defer s.pool.Put(conn)
	defer sqlitex.Transaction(conn)(&err)
	return fn(&Tx{conn: conn})
}

// Update runs fn in an exclusive write transaction. If fn returns an error or
// panics, all changes are rolled back.
func (s *Store) Update(ctx context.Context, fn func(tx *Tx) error) (err error) {
	s.writer.Lock()
	defer s.writer.Unlock()

	conn, err := s.pool.Take(ctx)
	if err != nil {
		return err
	}
	defer s.pool.Put(conn)
	end, err := sqlitex.ImmediateTransaction(conn)
	if err != nil {
		return err
	}
	defer end(&err)
	return fn(&Tx{conn: conn})
}

// Savepoint runs fn in a nested SQLite savepoint. If fn returns an error, only
// fn's writes are undone and the enclosing transaction carries on; otherwise
// they become part of it.
func (tx *Tx) Savepoint(fn func() error) (err error) {
	defer sqlitex.Save(tx.conn)(&err)
	return fn()
}

func (tx *Tx) exec(query string, args ...any) error {
	return sqlitex.Execute(tx.conn, query, &sqlitex.ExecOptions{Args: args})
}

func (tx *Tx) query(query string, fn func(*sqlite.Stmt) error, args ...any) error {
	return sqlitex.Execute(tx.conn, query, &sqlitex.ExecOptions{
		Args:       args,
		ResultFunc: fn,
	})
}

func (tx *Tx) queryInt64(query string, args ...any) (val int64, found bool, err error) {
	err = tx.query(query, func(stmt *sqlite.Stmt) error {
		val = stmt.ColumnInt64(0)
		found = true
		return nil
	}, args...)
	return val, found, err
}

func unix(t time.Time) int64 {
	return t.UTC().Unix()
}

func fromUnix(sec int64) time.Time {
	return time.Unix(sec, 0).UTC()
}

func nullableUnix(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Unix()
}

func fromNullableUnix(stmt *sqlite.Stmt, col int) *time.Time {
	if stmt.ColumnIsNull(col) {
		return nil
	}
	t := fromUnix(stmt.ColumnInt64(col))
	return &t
}

func fromNullableInt(stmt *sqlite.Stmt, col int) *int {
	if stmt.ColumnIsNull(col) {
		return nil
	}
	v := stmt.ColumnInt(col)
	return &v
}

func nullableID(id int) any {
	if id == 0 {
		return nil
	}
	return id
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
