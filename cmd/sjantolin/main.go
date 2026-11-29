// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command sjantolin serves the game.
//
//	sjantolin -env <environment> [serve [-addr host:port] [-db path] [-trust-proxy]]
//	sjantolin -env <environment> initdb [-db path]
//	sjantolin -env <environment> bootstrap [-db path] [-map name-or-file] [-admin name] [-email addr] [-password pw]
//	sjantolin -env <environment> tick [-db path] <ap|hourly|day>
//	sjantolin -env <environment> admin [-db path] <set-dev|unset-dev|change-password|grant-badge|ban|unban> ...
//	sjantolin -env <environment> play [-db path] [-seed N] [-now RFC3339] [-verbose] <script.jsonl>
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
	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/dotenv"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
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
		fmt.Fprintln(stderr, "  initdb     create the database tables")
		fmt.Fprintln(stderr, "  bootstrap  load the world map and create the initial developer account")
		fmt.Fprintln(stderr, "  tick       run one tick group (ap, hourly, or day)")
		fmt.Fprintln(stderr, "  admin      manage player accounts (set-dev, unset-dev, change-password, grant-badge, ban, unban)")
		fmt.Fprintln(stderr, "  play       run a scripted playthrough (.jsonl)")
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
	case "initdb":
		if err := dotenv.Load(*env); err != nil {
			return fmt.Errorf("-env %q: %w", *env, err)
		}
		return initDB(ctx, rest, stdout, stderr)
	case "bootstrap":
		if err := dotenv.Load(*env); err != nil {
			return fmt.Errorf("-env %q: %w", *env, err)
		}
		return bootstrap(ctx, rest, stdout, stderr)
	case "tick":
		if err := dotenv.Load(*env); err != nil {
			return fmt.Errorf("-env %q: %w", *env, err)
		}
		return runTick(ctx, rest, stdout, stderr)
	case "admin":
		if err := dotenv.Load(*env); err != nil {
			return fmt.Errorf("-env %q: %w", *env, err)
		}
		return runAdmin(ctx, rest, stdout, stderr)
	case "play":
		if err := dotenv.Load(*env); err != nil {
			return fmt.Errorf("-env %q: %w", *env, err)
		}
		return runPlay(ctx, rest, stdout, stderr)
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

// dbFlag defines the -db flag shared by serve, initdb, and bootstrap.
func dbFlag(fs *flag.FlagSet, db *string) {
	fs.StringVar(db, "db", cmp.Or(os.Getenv("SJANTOLIN_DATABASE"), "sjantolin.db"),
		"database file, or "+store.Memory+" for an in-memory database (default from $SJANTOLIN_DATABASE)")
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
	dbFlag(fs, &cfg.db)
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

// initDB creates the database file if it does not exist and applies the schema.
// It is safe to repeat on an existing database.
func initDB(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var db string
	fs := flag.NewFlagSet("sjantolin initdb", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbFlag(fs, &db)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("initdb: unexpected argument %q", fs.Arg(0))
	}

	if _, err := data.Load(); err != nil {
		return err
	}
	st, err := store.Open(db)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if err := st.InitSchema(ctx); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "initialized schema in %s\n", db)
	return err
}

// bootstrap initializes the schema, loads the world map, and creates an
// initial developer account if one does not already exist.
// Coffee: bin/dev/bootstrap-production
func bootstrap(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var db, mapArg, adminName, adminEmail, adminPassword string
	fs := flag.NewFlagSet("sjantolin bootstrap", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbFlag(fs, &db)
	fs.StringVar(&mapArg, "map", "shintolin.tsv", "embedded map name (shintolin.tsv) or path to a TSV map file")
	fs.StringVar(&adminName, "admin", "Ecce", "initial developer character name")
	fs.StringVar(&adminEmail, "email", "ecce@example.com", "initial developer email")
	fs.StringVar(&adminPassword, "password", "password", "initial developer password")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("bootstrap: unexpected argument %q", fs.Arg(0))
	}

	d, err := data.Load()
	if err != nil {
		return err
	}

	opts := game.BootstrapOptions{
		MapName:       mapArg,
		AdminName:     adminName,
		AdminEmail:    adminEmail,
		AdminPassword: adminPassword,
	}
	if raw, readErr := os.ReadFile(mapArg); readErr == nil {
		tiles, parseErr := data.ParseMapTSV(string(raw))
		if parseErr != nil {
			return parseErr
		}
		opts.Tiles = tiles
	}

	st, err := store.Open(db)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	res, err := game.Bootstrap(ctx, st, d, opts)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "bootstrapped %s: %d tiles loaded (admin %q id=%d created=%t)\n",
		db, res.TilesLoaded, adminName, res.AdminID, res.AdminCreated)
	return err
}

// runTick runs one periodic tick group (ap, hourly, or day) on demand.
// Coffee: bin/tick_ap/_tick, bin/tick_hourly/_tick, bin/tick_day/_tick
func runTick(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var db string
	fs := flag.NewFlagSet("sjantolin tick", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbFlag(fs, &db)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("tick: expected one tick group (ap, hourly, or day)")
	}
	group := fs.Arg(0)
	if _, err := game.TickBoundary(group, time.Now()); err != nil {
		return fmt.Errorf("tick: %w", err)
	}

	d, err := data.Load()
	if err != nil {
		return err
	}
	st, err := store.Open(db)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	if err := st.InitSchema(ctx); err != nil {
		return err
	}

	clock := game.ForcedSeasonClock(os.Getenv("SJANTOLIN_FORCE_SEASON"))
	rep, err := game.RunTick(ctx, st, d, clock(), game.NewRandomRand(), group)
	if err != nil {
		return err
	}

	switch group {
	case game.TickAP:
		_, err = fmt.Fprintf(stdout, "tick ap: ap_recovered=%d creatures_moved=%d\n",
			rep.APRecovered, rep.CreaturesMoved)
	case game.TickHourly:
		_, err = fmt.Fprintf(stdout, "tick hourly: members_promoted=%d campfires_diminished=%d campfires_destroyed=%d players_drowned=%d\n",
			rep.MembersPromoted, rep.CampfiresDiminished, rep.CampfiresDestroyed, rep.PlayersDrowned)
	case game.TickDay:
		_, err = fmt.Fprintf(stdout, "tick day: elections_changed=%d fields_grown=%d creatures_spawned=%d tiles_grown=%d food_rotted=%d storm_hits=%d storm_destroyed=%d items_decayed=%d auto_ate=%d hungered=%d\n",
			rep.ElectionsChanged, rep.FieldsGrown, rep.CreaturesSpawned, rep.TilesGrown,
			rep.FoodRotted, rep.StormBuildingsHit, rep.StormBuildingsDestroyed,
			rep.ItemsDecayed, rep.PlayersAutoAte, rep.PlayersHungered)
	}
	return err
}

// runAdmin runs one administrative account command against the SQLite database.
//
// Coffee: bin/admin/change_password, bin/admin/grant_badge
func runAdmin(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var db string
	fs := flag.NewFlagSet("sjantolin admin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: sjantolin -env <environment> admin [-db path] <subcommand> [args...]")
		fmt.Fprintln(stderr, "\nsubcommands:")
		fmt.Fprintln(stderr, "  set-dev <player>                 grant developer access")
		fmt.Fprintln(stderr, "  unset-dev <player>               revoke developer access")
		fmt.Fprintln(stderr, "  change-password <player> <pw>    replace a player's password")
		fmt.Fprintln(stderr, "  grant-badge <player> <badge_id>  grant a badge to a player")
		fmt.Fprintln(stderr, "  ban <player>                     ban a player")
		fmt.Fprintln(stderr, "  unban <player>                   unban a player")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	dbFlag(fs, &db)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("admin: expected a subcommand (set-dev, unset-dev, change-password, grant-badge, ban, unban)")
	}
	sub := fs.Arg(0)
	subArgs := fs.Args()[1:]

	switch sub {
	case "set-dev", "unset-dev", "ban", "unban":
		if len(subArgs) != 1 {
			return fmt.Errorf("admin %s: expected 1 argument (<player>)", sub)
		}
	case "change-password":
		if len(subArgs) != 2 {
			return fmt.Errorf("admin change-password: expected 2 arguments (<player> <password>)")
		}
	case "grant-badge":
		if len(subArgs) != 2 {
			return fmt.Errorf("admin grant-badge: expected 2 arguments (<player> <badge_id>)")
		}
	default:
		return fmt.Errorf("admin %q: %w", sub, ErrUnknownCommand)
	}

	d, err := data.Load()
	if err != nil {
		return err
	}
	st, err := store.Open(db)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	if err := st.InitSchema(ctx); err != nil {
		return err
	}

	var msg string
	err = st.Update(ctx, func(tx *store.Tx) error {
		switch sub {
		case "set-dev":
			c, err := game.AdminSetDeveloper(tx, subArgs[0], true)
			if err != nil {
				return err
			}
			msg = fmt.Sprintf("granted developer status to %s (%s)", c.Name, c.Slug)
		case "unset-dev":
			c, err := game.AdminSetDeveloper(tx, subArgs[0], false)
			if err != nil {
				return err
			}
			msg = fmt.Sprintf("revoked developer status from %s (%s)", c.Name, c.Slug)
		case "change-password":
			c, err := game.AdminChangePassword(tx, subArgs[0], subArgs[1], 0)
			if err != nil {
				return err
			}
			msg = fmt.Sprintf("changed password for %s (%s)", c.Name, c.Slug)
		case "grant-badge":
			c, err := game.AdminGrantBadge(tx, d, time.Now().UTC(), subArgs[0], subArgs[1])
			if err != nil {
				return err
			}
			msg = fmt.Sprintf("granted badge %q to %s (%s)", subArgs[1], c.Name, c.Slug)
		case "ban":
			c, err := game.AdminSetBanned(tx, subArgs[0], true)
			if err != nil {
				return err
			}
			msg = fmt.Sprintf("banned %s (%s)", c.Name, c.Slug)
		case "unban":
			c, err := game.AdminSetBanned(tx, subArgs[0], false)
			if err != nil {
				return err
			}
			msg = fmt.Sprintf("unbanned %s (%s)", c.Name, c.Slug)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("admin %s: %w", sub, err)
	}
	_, err = fmt.Fprintln(stdout, msg)
	return err
}

// runPlay executes a scripted JSONL playthrough against an in-memory or file-backed SQLite database.
func runPlay(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var db, nowStr string
	var seed uint64
	var verbose bool

	fs := flag.NewFlagSet("sjantolin play", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: sjantolin -env <environment> play [-db path] [-seed N] [-now RFC3339] [-verbose] <script.jsonl>")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	fs.StringVar(&db, "db", store.Memory, "database file, or "+store.Memory+" for an in-memory database")
	fs.Uint64Var(&seed, "seed", 1, "initial deterministic PRNG seed")
	fs.StringVar(&nowStr, "now", "", "initial simulated UTC timestamp in RFC3339 format")
	fs.BoolVar(&verbose, "verbose", false, "print each executed step")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("play: expected one script path (.jsonl or - for stdin)")
	}

	var startNow time.Time
	if nowStr != "" {
		var err error
		startNow, err = time.Parse(time.RFC3339, nowStr)
		if err != nil {
			return fmt.Errorf("play: invalid -now %q: %w", nowStr, err)
		}
	}

	scriptPath := fs.Arg(0)
	var r io.Reader
	if scriptPath == "-" {
		r = os.Stdin
	} else {
		f, err := os.Open(scriptPath)
		if err != nil {
			return fmt.Errorf("play: %w", err)
		}
		defer f.Close()
		r = f
	}

	d, err := data.Load()
	if err != nil {
		return err
	}
	st, err := store.Open(db)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	res, err := game.RunPlayScript(ctx, st, d, r, game.PlayOptions{
		Seed:    seed,
		Now:     startNow,
		Verbose: verbose,
		Output:  stdout,
	})
	if err != nil {
		return fmt.Errorf("play %s: %w", scriptPath, err)
	}
	_, err = fmt.Fprintf(stdout, "play %s: ok (%d steps, %d assertions, final=%s)\n",
		scriptPath, res.StepsExecuted, res.Assertions, res.FinalTime.Format(time.RFC3339))
	return err
}

// serve starts the HTTP server and tick scheduler, stopping both cleanly when ctx is cancelled.
func serve(ctx context.Context, env string, args []string, stderr io.Writer) error {
	cfg, err := parseServeFlags(args, stderr)
	if err != nil {
		return err
	}

	d, err := data.Load()
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.db)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	if err := st.InitSchema(ctx); err != nil {
		return err
	}

	rng := game.NewRandomRand()
	handler, err := web.NewHandler(web.Config{
		Store:      st,
		Data:       d,
		Clock:      game.ForcedSeasonClock(os.Getenv("SJANTOLIN_FORCE_SEASON")),
		Rand:       rng,
		TrustProxy: cfg.trustProxy,
	})
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", cfg.addr)
	if err != nil {
		return err
	}

	schedCtx, stopSched := context.WithCancel(ctx)
	schedDone := make(chan struct{})
	sched := game.NewScheduler(st, d, nil, rng, func(format string, args ...any) {
		fmt.Fprintf(stderr, "sjantolin: "+format+"\n", args...)
	})
	go func() {
		defer close(schedDone)
		_ = sched.Run(schedCtx)
	}()
	defer func() {
		stopSched()
		<-schedDone
	}()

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
