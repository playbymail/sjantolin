// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/playbymail/sjantolin/internal/store"
)

func TestTickBoundary(t *testing.T) {
	est := time.FixedZone("EST", -5*3600)
	// 2026-06-01 19:27:45 EST == 2026-06-02 00:27:45 UTC
	now := time.Date(2026, 6, 1, 19, 27, 45, 0, est)

	cases := []struct {
		group string
		want  time.Time
	}{
		{TickAP, time.Date(2026, 6, 2, 0, 20, 0, 0, time.UTC)},
		{TickHourly, time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC)},
		{TickDay, time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		got, err := TickBoundary(tc.group, now)
		if err != nil {
			t.Fatalf("TickBoundary(%s): %v", tc.group, err)
		}
		if !got.Equal(tc.want) {
			t.Errorf("TickBoundary(%s) = %v, want %v", tc.group, got, tc.want)
		}
	}

	if _, err := TickBoundary("bogus", now); !errors.Is(err, ErrUnknownTickGroup) {
		t.Errorf("TickBoundary(bogus) err = %v, want ErrUnknownTickGroup", err)
	}

	next := NextTickBoundary(now)
	wantNext := time.Date(2026, 6, 2, 0, 30, 0, 0, time.UTC)
	if !next.Equal(wantNext) {
		t.Errorf("NextTickBoundary = %v, want %v", next, wantNext)
	}

	// Exactly on a boundary advances to the next 10-minute mark.
	exact := time.Date(2026, 6, 2, 0, 30, 0, 0, time.UTC)
	if got := NextTickBoundary(exact); !got.Equal(exact.Add(10 * time.Minute)) {
		t.Errorf("NextTickBoundary(exact) = %v, want %v", got, exact.Add(10*time.Minute))
	}
}

func TestSchedulerLifecycleAndRestart(t *testing.T) {
	st, d := openTickTestEnv(t)

	now := time.Date(2026, 6, 1, 23, 45, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	// Seed a player with 50 AP and 12 hunger so we can verify ticks run only when due.
	var pid int
	if err := st.Update(t.Context(), func(tx *store.Tx) error {
		_ = tx.UpsertTile(0, 0, 0, "grassland_1", "")
		pid = mustCreatePlayer(t, tx, "Walker", 0, 0, 0, now).ID
		return tx.ChangeAP(pid, -50000, 0, maxAPMilli, nil)
	}); err != nil {
		t.Fatal(err)
	}

	sched := NewScheduler(st, d, clock, NewRand(101), nil)

	// 1. Fresh DB: first Step initializes ticks table without running any tick.
	ran, err := sched.Step(t.Context())
	if err != nil {
		t.Fatalf("initial Step: %v", err)
	}
	if len(ran) != 0 {
		t.Fatalf("fresh DB ran %d groups (%+v), want 0", len(ran), ran)
	}
	_ = st.View(t.Context(), func(tx *store.Tx) error {
		c, _ := tx.CharacterByID(pid)
		if c.APMilli != 50000 || c.Hunger != 12 {
			t.Errorf("after fresh init: ap=%d hunger=%d, want 50000, 12", c.APMilli, c.Hunger)
		}
		for _, g := range AllTickGroups {
			last, ok, err := tx.TickLastRun(g)
			if err != nil || !ok {
				t.Errorf("TickLastRun(%s) ok=%t err=%v, want seeded", g, ok, err)
			}
			wantB, _ := TickBoundary(g, now)
			if !last.Equal(wantB) {
				t.Errorf("TickLastRun(%s) = %v, want %v", g, last, wantB)
			}
		}
		return nil
	})

	// 2. Within same 10-minute window (23:49): nothing runs.
	now = time.Date(2026, 6, 1, 23, 49, 59, 0, time.UTC)
	ran, err = sched.Step(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(ran) != 0 {
		t.Fatalf("within window ran %+v, want 0", ran)
	}

	// 3. Cross 23:50: only ap runs.
	now = time.Date(2026, 6, 1, 23, 50, 0, 0, time.UTC)
	ran, err = sched.Step(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(ran) != 1 || ran[0].Group != TickAP || ran[0].APRecovered != 1 {
		t.Fatalf("at 23:50 ran = %+v, want only ap with 1 recovered", ran)
	}

	// 4. Cross midnight (00:00 next day): ap, hourly, and day all run once.
	now = time.Date(2026, 6, 2, 0, 0, 5, 0, time.UTC)
	ran, err = sched.Step(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(ran) != 3 || ran[0].Group != TickAP || ran[1].Group != TickHourly || ran[2].Group != TickDay {
		t.Fatalf("at midnight ran = %+v, want [ap hourly day]", ran)
	}
	_ = st.View(t.Context(), func(tx *store.Tx) error {
		c, _ := tx.CharacterByID(pid)
		if c.APMilli != 51000 || c.Hunger != 11 {
			t.Errorf("after midnight: ap=%d hunger=%d, want 51000, 11", c.APMilli, c.Hunger)
		}
		return nil
	})

	// 5. Simulate 3 days of server downtime and restart with a fresh Scheduler instance.
	// Missed ticks must run AT MOST ONCE per group, not 432 times for AP.
	now = time.Date(2026, 6, 5, 14, 22, 0, 0, time.UTC)
	restarted := NewScheduler(st, d, clock, NewRand(202), nil)
	ran, err = restarted.Step(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(ran) != 3 || ran[0].Group != TickAP || ran[1].Group != TickHourly || ran[2].Group != TickDay {
		t.Fatalf("after 3d downtime ran = %+v, want [ap hourly day] once each", ran)
	}
	_ = st.View(t.Context(), func(tx *store.Tx) error {
		c, _ := tx.CharacterByID(pid)
		// Only one AP tick (+500) after 51000 -> 51500.
		if c.APMilli != 51500 {
			t.Errorf("after downtime catch-up APMilli = %d, want 51500 (at most once)", c.APMilli)
		}
		lastAP, _, _ := tx.TickLastRun(TickAP)
		if !lastAP.Equal(time.Date(2026, 6, 5, 14, 20, 0, 0, time.UTC)) {
			t.Errorf("lastAP = %v, want 2026-06-05 14:20 UTC", lastAP)
		}
		return nil
	})

	// 6. Immediate second Step after catch-up runs nothing.
	ran, err = restarted.Step(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(ran) != 0 {
		t.Fatalf("second Step after catch-up ran = %+v, want 0", ran)
	}
}

func TestSchedulerRunStopsOnCancel(t *testing.T) {
	st, d := openTickTestEnv(t)
	now := time.Date(2026, 6, 1, 12, 5, 0, 0, time.UTC)
	sched := NewScheduler(st, d, func() time.Time { return now }, NewRand(1), nil)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- sched.Run(ctx)
	}()

	// Wait briefly for startup Step to initialize ticks table.
	deadline := time.Now().Add(2 * time.Second)
	for {
		var seeded bool
		_ = st.View(t.Context(), func(tx *store.Tx) error {
			_, ok, _ := tx.TickLastRun(TickAP)
			seeded = ok
			return nil
		})
		if seeded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scheduler did not complete initial Step")
		}
		time.Sleep(5 * time.Millisecond)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run returned %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Scheduler.Run did not stop on cancel")
	}
}
