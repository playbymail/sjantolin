// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command sjantolin serves the game.
//
//	sjantolin -env <environment> [serve [-addr host:port] [-db path] [-trust-proxy]]
//	sjantolin version
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/playbymail/sjantolin"
	"github.com/playbymail/sjantolin/internal/cerrs"
	"github.com/playbymail/sjantolin/internal/dotenv"
	"github.com/playbymail/sjantolin/internal/web"
)

const (
	ErrUnknownCommand = cerrs.Error("unknown command")
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if errors.Is(err, flag.ErrHelp) {
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "sjantolin:", err)
		os.Exit(1)
	}
}

// run parses the global flags and runs one subcommand; with none it serves.
// It returns when the subcommand finishes or ctx is cancelled.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	global := flag.NewFlagSet("sjantolin", flag.ContinueOnError)
	global.SetOutput(stderr)
	global.Usage = func() {
		fmt.Fprintln(stderr, "usage: sjantolin -env <environment> [command] [flags]")
		fmt.Fprintln(stderr, "\ncommands:")
		fmt.Fprintln(stderr, "  serve      run the web server (the default)")
		fmt.Fprintln(stderr, "  version    print the version")
		fmt.Fprintln(stderr, "\nflags:")
		global.PrintDefaults()
	}
	env := global.String("env", os.Getenv("PBEM_ENV"),
		"environment: development, test, production or agent (default $PBEM_ENV)")
	if err := global.Parse(args); err != nil {
		return err
	}

	command, rest := "serve", global.Args()
	if len(rest) > 0 {
		command, rest = rest[0], rest[1:]
	}

	switch command {
	case "version":
		_, err := fmt.Fprintln(stdout, sjantolin.Version().String())
		return err
	case "serve":
		// The environment files supply the defaults for the serve flags,
		// so they are loaded before those flags are defined.
		if err := dotenv.Load(*env); err != nil {
			return fmt.Errorf("-env %q: %w", *env, err)
		}
		return serve(ctx, *env, rest, stderr)
	default:
		return fmt.Errorf("%q: %w", command, ErrUnknownCommand)
	}
}

// serveConfig is the result of parsing the serve flags.
type serveConfig struct {
	addr       string
	db         string
	trustProxy bool
}

// parseServeFlags reads the serve flags, taking each default from the
// SJANTOLIN_ variable of the same meaning.
func parseServeFlags(args []string, stderr io.Writer) (serveConfig, error) {
	var cfg serveConfig

	// A bad SJANTOLIN_TRUST_PROXY must not silently turn the setting off.
	trustProxy := false
	if v, ok := os.LookupEnv("SJANTOLIN_TRUST_PROXY"); ok && v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return cfg, fmt.Errorf("SJANTOLIN_TRUST_PROXY=%q: not a boolean", v)
		}
		trustProxy = b
	}

	fs := flag.NewFlagSet("sjantolin serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&cfg.addr, "addr",
		net.JoinHostPort(
			cmp.Or(os.Getenv("SJANTOLIN_HOST"), "localhost"),
			cmp.Or(os.Getenv("SJANTOLIN_PORT"), "8080")),
		"listen address (default from $SJANTOLIN_HOST and $SJANTOLIN_PORT)")
	fs.StringVar(&cfg.db, "db", cmp.Or(os.Getenv("SJANTOLIN_DATABASE"), "sjantolin.db"),
		"database file (default from $SJANTOLIN_DATABASE)")
	fs.BoolVar(&cfg.trustProxy, "trust-proxy", trustProxy,
		"take the client address from X-Forwarded-For (default from $SJANTOLIN_TRUST_PROXY)")
	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	if fs.NArg() > 0 {
		return cfg, fmt.Errorf("serve: unexpected argument %q", fs.Arg(0))
	}
	return cfg, nil
}

// serve starts the HTTP server and stops it cleanly when ctx is cancelled.
func serve(ctx context.Context, env string, args []string, stderr io.Writer) error {
	cfg, err := parseServeFlags(args, stderr)
	if err != nil {
		return err
	}

	handler, err := web.NewHandler(web.Config{
		TrustProxy: cfg.trustProxy,
	})
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", cfg.addr)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		fmt.Fprintf(stderr, "sjantolin %s (%s): listening on http://%s\n",
			sjantolin.Version().String(), env, ln.Addr().String())
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return <-errCh
	}
}
