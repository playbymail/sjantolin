// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"context"
	"fmt"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/store"
)

// TickBoundary returns the UTC schedule boundary at or before now for group:
//   - "ap":     10-minute boundary (:00, :10, :20, :30, :40, :50)
//   - "hourly": top of the hour (:00)
//   - "day":    UTC midnight (00:00)
//
// Coffee: clock.js
func TickBoundary(group string, now time.Time) (time.Time, error) {
	u := now.UTC()
	switch group {
	case TickAP:
		return u.Truncate(10 * time.Minute), nil
	case TickHourly:
		return u.Truncate(time.Hour), nil
	case TickDay:
		return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC), nil
	default:
		return time.Time{}, fmt.Errorf("%q: %w", group, ErrUnknownTickGroup)
	}
}

// NextTickBoundary returns the next 10-minute UTC boundary strictly after now.
//
// Coffee: clock.js
func NextTickBoundary(now time.Time) time.Time {
	return now.UTC().Truncate(10 * time.Minute).Add(10 * time.Minute)
}

// Scheduler runs the periodic ap, hourly, and day tick groups on UTC
// wall-clock boundaries, recording completed boundaries in the ticks table.
//
// On a brand-new database (missing rows in ticks), each group is initialized
// to the current boundary without executing so a fresh world does not
// immediately storm or starve. After downtime, any group whose boundary has
// advanced past its recorded last_run executes at most once and advances
// last_run to the current boundary.
//
// Coffee: clock.js
type Scheduler struct {
	store *store.Store
	data  *data.Data
	clock func() time.Time
	rng   *Rand
	logf  func(format string, args ...any)
}

// NewScheduler constructs a tick scheduler. If clock is nil it defaults to
// time.Now().UTC(); if rng is nil it defaults to NewRandomRand(); if logf is
// nil logging is suppressed.
func NewScheduler(st *store.Store, d *data.Data, clock func() time.Time, rng *Rand, logf func(string, ...any)) *Scheduler {
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	if rng == nil {
		rng = NewRandomRand()
	}
	return &Scheduler{
		store: st,
		data:  d,
		clock: clock,
		rng:   rng,
		logf:  logf,
	}
}

// Step checks all tick groups (ap, hourly, day) against the current clock time.
// Each group runs in its own Store.Update transaction:
//   - If the group has no row in ticks yet, its current boundary is recorded
//     without running the tick.
//   - If the current boundary is strictly after last_run, the tick runs once
//     and last_run is updated to the current boundary atomically.
//   - Otherwise the group is skipped.
//
// Step returns a TickReport for every group that actually executed.
func (s *Scheduler) Step(ctx context.Context) ([]TickReport, error) {
	now := s.clock().UTC()
	var ran []TickReport

	for _, group := range AllTickGroups {
		if err := ctx.Err(); err != nil {
			return ran, err
		}
		boundary, err := TickBoundary(group, now)
		if err != nil {
			return ran, err
		}

		var rep TickReport
		var didRun bool

		err = s.store.Update(ctx, func(tx *store.Tx) error {
			last, ok, err := tx.TickLastRun(group)
			if err != nil {
				return err
			}
			if !ok {
				// Fresh database: seed boundary without running the tick.
				return tx.SetTickLastRun(group, boundary)
			}
			if !boundary.After(last) {
				return nil
			}
			r, err := RunTickTx(tx, s.data, now, s.rng, group)
			if err != nil {
				return err
			}
			if err := tx.SetTickLastRun(group, boundary); err != nil {
				return err
			}
			r.Boundary = boundary
			rep = r
			didRun = true
			return nil
		})
		if err != nil {
			return ran, fmt.Errorf("tick %s: %w", group, err)
		}
		if didRun {
			ran = append(ran, rep)
		}
	}
	return ran, nil
}

// Run performs an initial startup Step (initializing a fresh database or
// catching up missed ticks at most once), then wakes on every 10-minute UTC
// boundary until ctx is cancelled.
func (s *Scheduler) Run(ctx context.Context) error {
	if _, err := s.Step(ctx); err != nil && ctx.Err() == nil && s.logf != nil {
		s.logf("tick scheduler startup error: %v", err)
	}

	for {
		now := s.clock().UTC()
		wait := NextTickBoundary(now).Sub(now)
		if wait < 10*time.Millisecond {
			wait = 10 * time.Millisecond
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
			if _, err := s.Step(ctx); err != nil && ctx.Err() == nil && s.logf != nil {
				s.logf("tick scheduler error: %v", err)
			}
		}
	}
}
