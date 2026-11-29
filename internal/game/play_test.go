// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

func TestPlaythroughScript(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}
	st, err := store.Open(store.Memory)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	scriptPath := filepath.Join("..", "..", "scripts", "playthrough.jsonl")
	f, err := os.Open(scriptPath)
	if err != nil {
		t.Fatalf("open %s: %v", scriptPath, err)
	}
	defer f.Close()

	res, err := game.RunPlayScript(t.Context(), st, d, f, game.PlayOptions{Seed: 1})
	if err != nil {
		t.Fatalf("RunPlayScript(%s): %v", scriptPath, err)
	}
	if res.StepsExecuted < 100 {
		t.Errorf("StepsExecuted = %d, want >= 100", res.StepsExecuted)
	}
	if res.Assertions < 30 {
		t.Errorf("Assertions = %d, want >= 30", res.Assertions)
	}
}

func TestRunPlayScriptInlineAndErrors(t *testing.T) {
	d, err := data.Load()
	if err != nil {
		t.Fatalf("data.Load: %v", err)
	}

	t.Run("inline bootstrap, comments, and expect_error", func(t *testing.T) {
		st, err := store.Open(store.Memory)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = st.Close() }()

		script := `
# Leading comment
// Slash comment
{"op": "comment", "comment": "Explicit comment step"}
{"op": "bootstrap", "tiles": [{"x": 0, "y": 0, "terrain": "grassland_1", "region": "latis_plains"}], "admin": "Ecce"}
{"op": "register", "player": "Alice", "email": "alice@example.com", "password": "pw"}
{"op": "login", "email": "alice@example.com", "password": "wrong", "expect_error": "bad_pw"}
{"op": "assert_player", "player": "Alice", "hp": 50}
`
		var logBuf bytes.Buffer
		res, err := game.RunPlayScript(t.Context(), st, d, strings.NewReader(script), game.PlayOptions{
			Verbose: true,
			Output:  &logBuf,
		})
		if err != nil {
			t.Fatalf("RunPlayScript: %v\nlog:\n%s", err, logBuf.String())
		}
		if res.StepsExecuted != 4 || res.Assertions != 2 {
			t.Errorf("got steps=%d assertions=%d, want 4 and 2", res.StepsExecuted, res.Assertions)
		}
	})

	t.Run("rejects unknown field", func(t *testing.T) {
		st, err := store.Open(store.Memory)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = st.Close() }()

		_, err = game.RunPlayScript(t.Context(), st, d, strings.NewReader(`{"op":"clock","bogus":1}`), game.PlayOptions{})
		if err == nil || !strings.Contains(err.Error(), "unknown field") {
			t.Fatalf("err = %v, want unknown field error", err)
		}
	})

	t.Run("rejects unknown op", func(t *testing.T) {
		st, err := store.Open(store.Memory)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = st.Close() }()

		_, err = game.RunPlayScript(t.Context(), st, d, strings.NewReader(`{"op":"telepathy"}`), game.PlayOptions{})
		if err == nil || !strings.Contains(err.Error(), "unknown op") {
			t.Fatalf("err = %v, want unknown op error", err)
		}
	})

	t.Run("fails when expect_error does not trigger", func(t *testing.T) {
		st, err := store.Open(store.Memory)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = st.Close() }()

		_, err = game.RunPlayScript(t.Context(), st, d, strings.NewReader(`{"op":"clock","now":"2026-01-01T00:00:00Z","expect_error":"boom"}`), game.PlayOptions{})
		if err == nil || !strings.Contains(err.Error(), "expected error") {
			t.Fatalf("err = %v, want expected error failure", err)
		}
	})
}
