// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTempFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestAuditPassAndMissing(t *testing.T) {
	root := t.TempDir()

	// Create tracked CoffeeScript sources.
	writeTempFile(t, root, "commands/move.coffee", "# move\n")
	writeTempFile(t, root, "commands/index.coffee", "module.exports = {}\n")
	writeTempFile(t, root, "queries/cost.coffee", "# cost\n")
	writeTempFile(t, root, "data/actions/search.coffee", "# search\n")
	writeTempFile(t, root, "apps/game/routes/move.coffee", "# route\n")
	writeTempFile(t, root, "bin/tick_ap/recover_ap", "# tick\n")
	writeTempFile(t, root, "bin/tick_hunger/_tick", "# noop\n")

	// Create Go files with Coffee: doc comments (including comma lists and globs).
	writeTempFile(t, root, "internal/game/move.go", `package game
// Coffee: commands/move.coffee, queries/cost.coffee
func Move() {}

// Coffee: data/actions/*.coffee
func Actions() {}

// Coffee: bin/tick_ap/recover_ap (with note)
func TickAP() {}
`)
	writeTempFile(t, root, "internal/web/move.go", `package web
// Coffee: apps/game/routes/move.coffee
func handleMove() {}
`)
	// Test files should be ignored.
	writeTempFile(t, root, "internal/game/move_test.go", `package game
// Coffee: commands/index.coffee
`)

	waived := filepath.Join(root, "waived.txt")
	writeTempFile(t, root, "waived.txt", `
# Comment line
commands/index.coffee # barrel loader
bin/tick_hunger/_tick # noop stub
`)

	var stdout, stderr bytes.Buffer
	if err := run([]string{"-root", root, "-waived", waived, "-json"}, &stdout, &stderr); err != nil {
		t.Fatalf("expected audit to pass, got error: %v\nstdout: %s", err, stdout.String())
	}

	var rep Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal json report: %v", err)
	}
	if rep.TotalSources != 7 {
		t.Fatalf("TotalSources = %d, want 7", rep.TotalSources)
	}
	if len(rep.Ported) != 5 {
		t.Fatalf("len(Ported) = %d, want 5: %+v", len(rep.Ported), rep.Ported)
	}
	if len(rep.Waived) != 2 {
		t.Fatalf("len(Waived) = %d, want 2: %+v", len(rep.Waived), rep.Waived)
	}
	if len(rep.Missing) != 0 {
		t.Fatalf("Missing = %v, want empty", rep.Missing)
	}

	// Add an unported, unwaived CoffeeScript file and verify failure.
	writeTempFile(t, root, "commands/unported.coffee", "# missing\n")
	stdout.Reset()
	stderr.Reset()
	err := run([]string{"-root", root, "-waived", waived}, &stdout, &stderr)
	if err == nil {
		t.Fatalf("expected error for missing source, got nil")
	}
	if !strings.Contains(stdout.String(), "commands/unported.coffee") {
		t.Fatalf("expected missing path in output, got:\n%s", stdout.String())
	}
}

func TestAuditEmptyRepoAfterCutover(t *testing.T) {
	root := t.TempDir()
	writeTempFile(t, root, "internal/game/move.go", "package game\n// Coffee: commands/move.coffee\n")

	rep, err := Audit(root, filepath.Join(root, "nonexistent.txt"))
	if err != nil {
		t.Fatalf("Audit on post-cutover repo failed: %v", err)
	}
	if rep.TotalSources != 0 || len(rep.Missing) != 0 {
		t.Fatalf("unexpected report: %+v", rep)
	}
}
