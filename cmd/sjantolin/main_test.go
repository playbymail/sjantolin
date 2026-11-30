// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/playbymail/sjantolin"
	"github.com/playbymail/sjantolin/internal/dotenv"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

// syncBuffer is a bytes.Buffer that the server goroutine can write to while
// the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestVersion(t *testing.T) {
	var stdout bytes.Buffer
	// No -env: printing the version must not need an environment.
	if err := run(t.Context(), []string{"version"}, &stdout, io.Discard); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got, want := strings.TrimSpace(stdout.String()), sjantolin.Version().String(); got != want {
		t.Errorf("version = %q, want %q", got, want)
	}
}

func TestRunErrors(t *testing.T) {
	t.Setenv("PBEM_ENV", "")
	for _, tc := range []struct {
		name string
		args []string
		want error
	}{
		{"no environment", nil, dotenv.ErrMissingEnvironment},
		{"unknown environment", []string{"-env", "staging"}, dotenv.ErrUnknownEnvironment},
		{"unknown command", []string{"-env", "test", "frobnicate"}, ErrUnknownCommand},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := run(t.Context(), tc.args, io.Discard, io.Discard)
			if !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestParseServeFlags(t *testing.T) {
	t.Run("defaults come from the environment", func(t *testing.T) {
		t.Setenv("SJANTOLIN_HOST", "example.test")
		t.Setenv("SJANTOLIN_PORT", "1234")
		t.Setenv("SJANTOLIN_DATABASE", "tmp/x.db")
		t.Setenv("SJANTOLIN_TRUST_PROXY", "true")
		cfg, err := parseServeFlags(nil, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		want := serveConfig{addr: "example.test:1234", db: "tmp/x.db", trustProxy: true}
		if cfg != want {
			t.Errorf("cfg = %+v, want %+v", cfg, want)
		}
	})
	t.Run("flags override the environment", func(t *testing.T) {
		t.Setenv("SJANTOLIN_HOST", "example.test")
		t.Setenv("SJANTOLIN_PORT", "1234")
		t.Setenv("SJANTOLIN_DATABASE", "tmp/x.db")
		t.Setenv("SJANTOLIN_TRUST_PROXY", "true")
		cfg, err := parseServeFlags(
			[]string{"-addr", ":9", "-db", "y.db", "-trust-proxy=false"}, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		want := serveConfig{addr: ":9", db: "y.db", trustProxy: false}
		if cfg != want {
			t.Errorf("cfg = %+v, want %+v", cfg, want)
		}
	})
	t.Run("built-in defaults", func(t *testing.T) {
		for _, k := range []string{"SJANTOLIN_HOST", "SJANTOLIN_PORT", "SJANTOLIN_DATABASE", "SJANTOLIN_TRUST_PROXY"} {
			t.Setenv(k, "")
		}
		cfg, err := parseServeFlags(nil, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		want := serveConfig{addr: "localhost:8080", db: "sjantolin.db", trustProxy: false}
		if cfg != want {
			t.Errorf("cfg = %+v, want %+v", cfg, want)
		}
	})
	t.Run("bad trust-proxy variable is an error", func(t *testing.T) {
		t.Setenv("SJANTOLIN_TRUST_PROXY", "maybe")
		if _, err := parseServeFlags(nil, io.Discard); err == nil {
			t.Error("err = nil, want an error")
		}
	})
	t.Run("stray argument is an error", func(t *testing.T) {
		if _, err := parseServeFlags([]string{"extra"}, io.Discard); err == nil {
			t.Error("err = nil, want an error")
		}
	})
}

func TestInitDB(t *testing.T) {
	db := filepath.Join(t.TempDir(), "game.db")
	args := []string{"-env", "test", "initdb", "-db", db}
	for range 2 {
		var stdout bytes.Buffer
		if err := run(t.Context(), args, &stdout, io.Discard); err != nil {
			t.Fatalf("initdb: %v", err)
		}
		if !strings.Contains(stdout.String(), db) {
			t.Errorf("stdout = %q, want path %q", stdout.String(), db)
		}
	}
}

// setBootstrapEnv sets the bootstrap account variables for one test.
func setBootstrapEnv(t *testing.T, account, email, secret string) {
	t.Helper()
	t.Setenv(envBootstrapAccount, account)
	t.Setenv(envBootstrapEmail, email)
	t.Setenv(envBootstrapSecret, secret)
}

func TestBootstrap(t *testing.T) {
	setBootstrapEnv(t, "Founder", "founder@example.com", "correct horse battery")
	db := filepath.Join(t.TempDir(), "world.db")
	args := []string{"-env", "test", "bootstrap", "-db", db}
	var stdout bytes.Buffer
	if err := run(t.Context(), args, &stdout, io.Discard); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if !strings.Contains(stdout.String(), "4466 tiles") || !strings.Contains(stdout.String(), "created=true") ||
		!strings.Contains(stdout.String(), `"Founder"`) {
		t.Errorf("stdout = %q, want 4466 tiles, Founder, and created=true", stdout.String())
	}

	st, err := store.Open(db)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	err = st.View(t.Context(), func(tx *store.Tx) error {
		if _, err := tx.CharacterByName("Ecce"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("CharacterByName(Ecce) err = %v, want ErrNotFound", err)
		}
		_, err := game.Authorize(tx, "founder@example.com", "correct horse battery")
		return err
	})
	if err != nil {
		t.Fatalf("authorize bootstrap account: %v", err)
	}
}

// TestBootstrapAccountFromEnvironmentOnly checks that bootstrap refuses to run
// without the account variables, rejects a short secret, and no longer accepts
// the account on the command line.
func TestBootstrapAccountFromEnvironmentOnly(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		account, email, secret string
		extraArgs              []string
		want                   string
	}{
		{name: "no account", email: "founder@example.com", secret: "correct horse battery", want: envBootstrapAccount},
		{name: "no email", account: "Founder", secret: "correct horse battery", want: envBootstrapEmail},
		{name: "no secret", account: "Founder", email: "founder@example.com", want: envBootstrapSecret},
		{name: "short secret", account: "Founder", email: "founder@example.com", secret: "password", want: "at least 12 characters"},
		{name: "admin flag", account: "Founder", email: "founder@example.com", secret: "correct horse battery",
			extraArgs: []string{"-admin", "Ecce"}, want: "flag provided but not defined"},
		{name: "password flag", account: "Founder", email: "founder@example.com", secret: "correct horse battery",
			extraArgs: []string{"-password", "password"}, want: "flag provided but not defined"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setBootstrapEnv(t, tc.account, tc.email, tc.secret)
			db := filepath.Join(t.TempDir(), "world.db")
			args := append([]string{"-env", "test", "bootstrap", "-db", db}, tc.extraArgs...)
			err := run(t.Context(), args, io.Discard, io.Discard)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("bootstrap err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestTickCommand(t *testing.T) {
	db := filepath.Join(t.TempDir(), "tick.db")
	if err := run(t.Context(), []string{"-env", "test", "initdb", "-db", db}, io.Discard, io.Discard); err != nil {
		t.Fatalf("initdb: %v", err)
	}

	for _, tc := range []struct {
		group string
		want  string
	}{
		{"ap", "tick ap:"},
		{"hourly", "tick hourly:"},
		{"day", "tick day:"},
	} {
		var stdout bytes.Buffer
		err := run(t.Context(), []string{"-env", "test", "tick", "-db", db, tc.group}, &stdout, io.Discard)
		if err != nil {
			t.Fatalf("tick %s: %v", tc.group, err)
		}
		if !strings.Contains(stdout.String(), tc.want) {
			t.Errorf("tick %s stdout = %q, want substring %q", tc.group, stdout.String(), tc.want)
		}
	}

	if err := run(t.Context(), []string{"-env", "test", "tick", "-db", db, "bogus"}, io.Discard, io.Discard); !errors.Is(err, game.ErrUnknownTickGroup) {
		t.Errorf("tick bogus err = %v, want ErrUnknownTickGroup", err)
	}
	if err := run(t.Context(), []string{"-env", "test", "tick", "-db", db}, io.Discard, io.Discard); err == nil {
		t.Error("tick with no group: err = nil, want error")
	}
}

// TestServe starts the server on a free port, fetches static files over
// real HTTP, and checks that cancelling the context shuts it down cleanly.
func TestServe(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	db := filepath.Join(t.TempDir(), "serve.db")
	var stderr syncBuffer
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"-env", "test", "serve", "-addr", "127.0.0.1:0", "-db", db}, io.Discard, &stderr)
	}()

	const marker = "listening on "
	var base string
	deadline := time.Now().Add(5 * time.Second)
	for base == "" {
		select {
		case err := <-done:
			t.Fatalf("server exited early: %v\n%s", err, stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start:\n%s", stderr.String())
		}
		if _, after, ok := strings.Cut(stderr.String(), marker); ok {
			if line, _, ok := strings.Cut(after, "\n"); ok {
				base = line
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
	}

	for _, path := range []string{
		"/healthz",
		"/",
		"/login",
		"/reset-password",
		"/updates",
		"/faq",
		"/discord",
		"/sotg/2015-07-17",
		"/css/default.css",
		"/game/css/game2.css",
		"/game/css/tiles.css",
		"/tiles/p_grass.jpg",
		"/images/cave_art.jpg",
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s: status = %d, want 200", path, resp.StatusCode)
		}
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("run returned %v after cancel, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server did not stop after cancel")
	}
}

func TestAdminSubcommands(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "admin.db")

	setBootstrapEnv(t, "Ecce", "ecce@example.com", "initial-password")
	if err := run(t.Context(), []string{
		"-env", "test", "bootstrap", "-db", dbPath,
	}, io.Discard, io.Discard); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	for _, tc := range []struct {
		name    string
		args    []string
		wantSub string
	}{
		{"unset-dev", []string{"-env", "test", "admin", "-db", dbPath, "unset-dev", "Ecce"}, "revoked developer"},
		{"set-dev", []string{"-env", "test", "admin", "-db", dbPath, "set-dev", "ecce@example.com"}, "granted developer"},
		{"grant-badge", []string{"-env", "test", "admin", "-db", dbPath, "grant-badge", "ecce", "developer"}, `granted badge "developer"`},
		{"grant-ap", []string{"-env", "test", "admin", "-db", dbPath, "grant-ap", "Ecce"}, "granted full AP (100) to Ecce"},
		{"ban", []string{"-env", "test", "admin", "-db", dbPath, "ban", "Ecce"}, "banned Ecce"},
		{"unban", []string{"-env", "test", "admin", "-db", dbPath, "unban", "Ecce"}, "unbanned Ecce"},
		{"change-password", []string{"-env", "test", "admin", "-db", dbPath, "change-password", "ecce@example.com", "newpass99"}, "changed password"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := run(t.Context(), tc.args, &out, io.Discard); err != nil {
				t.Fatalf("run %v: %v", tc.args, err)
			}
			if !strings.Contains(out.String(), tc.wantSub) {
				t.Errorf("stdout = %q, want substring %q", out.String(), tc.wantSub)
			}
		})
	}

	t.Run("rejects unknown admin subcommand", func(t *testing.T) {
		err := run(t.Context(), []string{"-env", "test", "admin", "-db", dbPath, "bogus"}, io.Discard, io.Discard)
		if !errors.Is(err, ErrUnknownCommand) {
			t.Fatalf("err = %v, want ErrUnknownCommand", err)
		}
	})
}

func TestPlayCommand(t *testing.T) {
	old := stdin
	stdin = strings.NewReader(`{"do":"paint","terrain":"grassland_1","region":"latis_plains","x":0,"y":0}` + "\n")
	defer func() { stdin = old }()

	var stdout bytes.Buffer
	if err := run(t.Context(), []string{"-env", "test", "play", "-db", ":memory:"}, &stdout, io.Discard); err != nil {
		t.Fatalf("play stdin: %v", err)
	}
	if !strings.Contains(stdout.String(), `"ok":true`) {
		t.Errorf("stdout = %q, want JSON result with ok:true", stdout.String())
	}
}

func TestIsLoopback(t *testing.T) {
	for _, tc := range []struct {
		addr net.Addr
		want bool
	}{
		{&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8080}, true},
		{&net.TCPAddr{IP: net.IPv6loopback, Port: 8080}, true},
		{&net.TCPAddr{IP: net.IPv4zero, Port: 8080}, false},
		{&net.TCPAddr{IP: net.IPv6unspecified, Port: 8080}, false},
		{&net.TCPAddr{IP: net.IPv4(203, 0, 113, 5), Port: 8080}, false},
		{&net.UnixAddr{Name: "/tmp/s", Net: "unix"}, false},
	} {
		if got := isLoopback(tc.addr); got != tc.want {
			t.Errorf("isLoopback(%v) = %t, want %t", tc.addr, got, tc.want)
		}
	}
}

func TestBackupCommand(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "game.db")
	if err := run(t.Context(), []string{"-env", "test", "initdb", "-db", db}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "backup.db")

	var stdout bytes.Buffer
	if err := run(t.Context(), []string{"-env", "test", "backup", "-db", db, dest}, &stdout, io.Discard); err != nil {
		t.Fatalf("backup: %v", err)
	}
	if got, want := stdout.String(), "backed up "+db+" to "+dest+"\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Errorf("backup file: %v", err)
	}

	t.Run("file exists", func(t *testing.T) {
		err := run(t.Context(), []string{"-env", "test", "backup", "-db", db, dest}, io.Discard, io.Discard)
		if !errors.Is(err, os.ErrExist) {
			t.Errorf("err = %v, want ErrExist", err)
		}
	})
	t.Run("no database", func(t *testing.T) {
		missing := filepath.Join(dir, "missing.db")
		err := run(t.Context(), []string{"-env", "test", "backup", "-db", missing, filepath.Join(dir, "b2.db")}, io.Discard, io.Discard)
		if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("err = %v, want ErrNotExist", err)
		}
		if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
			t.Error("backup created the database it was asked to copy")
		}
	})
	for name, args := range map[string][]string{
		"no file":   {"-env", "test", "backup", "-db", db},
		"two files": {"-env", "test", "backup", "-db", db, "a.db", "b.db"},
	} {
		t.Run(name, func(t *testing.T) {
			err := run(t.Context(), args, io.Discard, io.Discard)
			if !errors.Is(err, ErrNoBackupFile) {
				t.Errorf("err = %v, want ErrNoBackupFile", err)
			}
		})
	}
}
