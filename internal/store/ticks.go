// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import "time"

// TickLastRun returns the boundary that a tick group last completed.
// ok is false if the group has never run.
func (tx *Tx) TickLastRun(name string) (last time.Time, ok bool, err error) {
	n, ok, err := tx.queryInt64("SELECT last_run FROM ticks WHERE name = ?", name)
	return fromUnix(n), ok, err
}

// SetTickLastRun records the boundary that a tick group last completed.
func (tx *Tx) SetTickLastRun(name string, last time.Time) error {
	return tx.exec(`INSERT INTO ticks (name, last_run) VALUES (?, ?)
		ON CONFLICT (name) DO UPDATE SET last_run = excluded.last_run`, name, unix(last))
}
