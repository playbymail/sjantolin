// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package web serves Sjantolin over HTTP: handlers, templates, and static files.
package web

import (
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/playbymail/sjantolin/internal/data"
	"github.com/playbymail/sjantolin/internal/game"
	"github.com/playbymail/sjantolin/internal/store"
)

// static holds the compiled CSS and public assets originally served by Express
// from apps/assets/stylus/ and apps/assets/public/.
//
//go:embed static
var static embed.FS

// MaxRequestBodyBytes caps every request body. The largest legitimate form is
// a settlement description (game.MaxSettlementDescriptionLength characters),
// far below this; without a cap, Go's form parser accepts up to 10 MB.
const MaxRequestBodyBytes = 1 << 20

// Config holds what the HTTP handlers need.
type Config struct {
	Store *store.Store
	Data  *data.Data
	Clock func() time.Time
	Rand  *game.Rand

	// TrustProxy makes the server take the client's address and scheme from
	// X-Forwarded-For and X-Forwarded-Proto. Set it only behind a reverse
	// proxy that sets them, or any client can spoof them.
	TrustProxy bool

	// BcryptCost overrides the bcrypt cost for new registrations.
	// Zero uses bcrypt.DefaultCost; tests may set bcrypt.MinCost.
	BcryptCost int

	// LoginRateLimit and RegisterRateLimit override the default per-IP
	// sliding-window rate limits (10/15m for login, 5/15m for register).
	LoginRateLimit    RateLimitConfig
	RegisterRateLimit RateLimitConfig

	// MoveCooldown, ActionCooldown, AttackBuildingCooldown, and ChatCooldown
	// override the per-character minimum gaps between move (1000ms), action
	// (1500ms), attack_building (60s), and chat (2s) requests. Zero uses
	// defaults; negative disables.
	MoveCooldown           time.Duration
	ActionCooldown         time.Duration
	AttackBuildingCooldown time.Duration
	ChatCooldown           time.Duration
}

type server struct {
	store                  *store.Store
	data                   *data.Data
	clock                  func() time.Time
	rng                    *game.Rand
	trustProxy             bool
	bcryptCost             int
	templates              *templateSet
	releaseNotes           []renderedReleaseNote
	sotgHTML               template.HTML
	loginLimiter           *rateLimiter
	registerLimiter        *rateLimiter
	moveCooldown           *cooldownTracker
	actionCooldown         *cooldownTracker
	attackBuildingCooldown *cooldownTracker
	chatCooldown           *cooldownTracker
}

func loadRawReleaseNotes() ([]data.ReleaseNote, error) {
	return data.LoadReleaseNotes()
}

// NewHandler returns the HTTP handler for the site.
//
// URLs preserve the paths served by the CoffeeScript Express apps
// (apps/website/app.coffee, apps/game/app.coffee, and apps/manage/app.coffee)
// so stylesheets, fonts, scripts, and tile images load unchanged.
//
// Coffee: apps/website/app.coffee
// Coffee: apps/game/app.coffee
// Coffee: apps/manage/app.coffee
func NewHandler(cfg Config) (http.Handler, error) {
	d := cfg.Data
	if d == nil {
		var err error
		d, err = data.Load()
		if err != nil {
			return nil, fmt.Errorf("load static data: %w", err)
		}
	}
	clock := cfg.Clock
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	rng := cfg.Rand
	if rng == nil {
		rng = game.NewRandomRand()
	}

	templates, err := loadTemplates()
	if err != nil {
		return nil, err
	}
	releaseNotes, err := renderAllReleaseNotes()
	if err != nil {
		return nil, err
	}
	sotgHTML, err := RenderMarkdown(data.SotG20150717())
	if err != nil {
		return nil, fmt.Errorf("render sotg: %w", err)
	}

	moveGap := cfg.MoveCooldown
	if moveGap == 0 {
		moveGap = 1000 * time.Millisecond
	}
	actionGap := cfg.ActionCooldown
	if actionGap == 0 {
		actionGap = 1500 * time.Millisecond
	}
	attackBuildingGap := cfg.AttackBuildingCooldown
	if attackBuildingGap == 0 {
		attackBuildingGap = 60 * time.Second
	}
	chatGap := cfg.ChatCooldown
	if chatGap == 0 {
		chatGap = 2 * time.Second
	}

	srv := &server{
		store:                  cfg.Store,
		data:                   d,
		clock:                  clock,
		rng:                    rng,
		trustProxy:             cfg.TrustProxy,
		bcryptCost:             cfg.BcryptCost,
		templates:              templates,
		releaseNotes:           releaseNotes,
		sotgHTML:               sotgHTML,
		loginLimiter:           newRateLimiter(defaultRateLimit(cfg.LoginRateLimit, 10, 15*time.Minute), clock),
		registerLimiter:        newRateLimiter(defaultRateLimit(cfg.RegisterRateLimit, 5, 15*time.Minute), clock),
		moveCooldown:           newCooldownTracker(moveGap, clock),
		actionCooldown:         newCooldownTracker(actionGap, clock),
		attackBuildingCooldown: newCooldownTracker(attackBuildingGap, clock),
		chatCooldown:           newCooldownTracker(chatGap, clock),
	}

	files, err := fs.Sub(static, "static")
	if err != nil {
		return nil, err
	}
	fileServer := noDirFileServer(files)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz)

	// Website pages & accounts (apps/website/routes/).
	mux.HandleFunc("GET /{$}", srv.handleHome)
	mux.HandleFunc("GET /updates", srv.handleUpdates)
	mux.HandleFunc("GET /faq", srv.handleFAQ)
	mux.HandleFunc("GET /discord", srv.handleDiscord)
	mux.HandleFunc("GET /sotg/2015-07-17", srv.handleSotG)
	mux.HandleFunc("GET /login", srv.handleLoginGet)
	mux.HandleFunc("POST /login", srv.handleLoginPost)
	mux.HandleFunc("GET /reset-password", srv.handleResetPassword)
	mux.HandleFunc("POST /logout", srv.handleLogout)
	mux.HandleFunc("POST /register", srv.handleRegister)
	mux.HandleFunc("GET /profile/{slug}", srv.handleProfileGet)
	mux.HandleFunc("POST /profile/{slug}", srv.handleProfilePost)
	mux.HandleFunc("GET /settlements/{slug}", srv.handleSettlementGet)
	mux.HandleFunc("POST /settlements/{slug}", srv.handleSettlementPost)
	mux.HandleFunc("POST /settlements/{slug}/vote", srv.handleSettlementVote)
	mux.HandleFunc("POST /settlements/{slug}/evict", srv.handleSettlementEvict)
	mux.HandleFunc("POST /settlements/{slug}/promote", srv.handleSettlementPromote)
	mux.HandleFunc("POST /settlements/{slug}/leave", srv.handleSettlementLeave)
	mux.HandleFunc("GET /rankings", srv.handleRankingsRedirect)
	mux.HandleFunc("GET /rankings/{$}", srv.handleRankingsRedirect)
	mux.HandleFunc("GET /rankings/{metric}", srv.handleRankings)
	mux.HandleFunc("GET /ip/{ip}", srv.handleIP)

	// Game screen and actions (apps/game/routes/).
	mux.HandleFunc("GET /game", srv.handleGame)
	mux.HandleFunc("GET /game/", srv.handleGame)
	mux.HandleFunc("POST /game/move/enter", srv.handleMoveEnter)
	mux.HandleFunc("POST /game/move/exit", srv.handleMoveExit)
	mux.HandleFunc("POST /game/move/{direction}", srv.handleMoveDirection)
	mux.HandleFunc("POST /game/actions/{action_key}", srv.handleAction)
	mux.HandleFunc("GET /game/chat", srv.handleChatGet)
	mux.HandleFunc("POST /game/chat", srv.handleChatPost)
	mux.HandleFunc("GET /game/settle", srv.handleSettleGet)
	mux.HandleFunc("POST /game/settle", srv.handleSettlePost)
	mux.HandleFunc("GET /game/skills", srv.handleSkillsGet)
	mux.HandleFunc("POST /game/skills/buy/{skill_id}", srv.handleSkillBuy)
	mux.HandleFunc("POST /game/skills/sell/{skill_id}", srv.handleSkillSell)
	mux.HandleFunc("GET /game/map", srv.handleMap)
	mux.HandleFunc("GET /game/terrains", srv.handleTerrains)
	mux.HandleFunc("GET /game/dev", srv.handleDevGet)
	mux.HandleFunc("POST /game/dev/replenish-ap", srv.handleDevReplenishAP)
	mux.HandleFunc("POST /game/dev/replenish-hp", srv.handleDevReplenishHP)
	mux.HandleFunc("POST /game/dev/daze", srv.handleDevDaze)
	mux.HandleFunc("POST /game/dev/destroy", srv.handleDevDestroy)
	mux.HandleFunc("POST /game/dev/remove-player/{slug}", srv.handleDevRemovePlayer)
	mux.HandleFunc("POST /game/dev/ban/{slug}", srv.handleDevBan)
	mux.HandleFunc("POST /game/dev/unban/{slug}", srv.handleDevUnban)
	mux.HandleFunc("POST /game/dev/announce", srv.handleDevAnnounce)
	mux.HandleFunc("POST /game/dev/teleport-to-coords", srv.handleDevTeleportToCoords)
	mux.HandleFunc("POST /game/dev/teleport-to-character", srv.handleDevTeleportToCharacter)
	mux.HandleFunc("POST /game/dev/teleport-to-random-tile", srv.handleDevTeleportToRandomTile)
	mux.HandleFunc("POST /game/dev/spawn", srv.handleDevSpawn)
	mux.HandleFunc("POST /game/dev/paint", srv.handleDevPaint)
	mux.HandleFunc("POST /game/dev/possess", srv.handleDevPossess)
	mux.HandleFunc("POST /game/dev/unpossess", srv.handleDevUnpossess)
	mux.HandleFunc("POST /game/dev/materialize", srv.handleDevMaterialize)
	mux.HandleFunc("POST /game/dev/construct", srv.handleDevConstruct)

	// Manage app (apps/manage/routes/).
	mux.HandleFunc("GET /manage", srv.handleManageIndex)
	mux.HandleFunc("GET /manage/{$}", srv.handleManageIndex)
	mux.HandleFunc("GET /manage/map", srv.handleManageMap)
	mux.HandleFunc("GET /manage/api/map", srv.handleManageAPIMapGet)
	mux.HandleFunc("POST /manage/api/map", srv.handleManageAPIMapPost)
	mux.HandleFunc("GET /manage/api/map/metadata", srv.handleManageAPIMetadata)
	mux.HandleFunc("GET /manage/api/map.tsv", srv.handleManageAPIMapTSV)
	mux.HandleFunc("GET /manage/allchat", srv.handleManageAllChat)

	// Website CSS (apps/website/app.coffee).
	mux.Handle("GET /css/default.css", serveFixedFile(files, "css/default.css"))
	mux.Handle("GET /css/apps/website.css", serveFixedFile(files, "css/apps/website.css"))
	mux.Handle("GET /css/apps/page.css", serveFixedFile(files, "css/apps/page.css"))

	// Game CSS (apps/game/app.coffee mounted at /game).
	mux.Handle("GET /game/css/game.css", serveFixedFile(files, "css/game.css"))
	mux.Handle("GET /game/css/game2.css", serveFixedFile(files, "css/game2.css"))
	mux.Handle("GET /game/css/tiles.css", serveFixedFile(files, "css/tiles.css"))

	// Favicons mounted on each Express sub-app.
	favicon := serveFixedFile(files, "favicon.ico")
	mux.Handle("GET /favicon.ico", favicon)
	mux.Handle("GET /game/favicon.ico", favicon)
	mux.Handle("GET /manage/favicon.ico", favicon)

	// Public static assets (apps/assets/public/).
	mux.Handle("GET /pbbgsite-b95d8094.txt", serveFixedFile(files, "pbbgsite-b95d8094.txt"))
	mux.Handle("GET /tiles/{file}", fileServer)
	mux.Handle("GET /images/{file}", fileServer)
	mux.Handle("GET /manage/{file}", fileServer)
	mux.Handle("GET /flipclock/{file}", fileServer)
	mux.Handle("GET /js/{path...}", fileServer)
	mux.Handle("GET /fonts/{path...}", fileServer)
	mux.Handle("GET /bootstrap-3.3.5-dist/{path...}", fileServer)

	return http.MaxBytesHandler(http.NewCrossOriginProtection().Handler(mux), MaxRequestBodyBytes), nil
}

// healthz reports that the server is up.
func healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

// serveFixedFile serves a single named file from fsys without exposing other paths.
func serveFixedFile(fsys fs.FS, name string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, fsys, name)
	})
}

// noDirFileServer serves regular files from fsys and answers 404 for
// directories so directory listings are never rendered.
func noDirFileServer(fsys fs.FS) http.Handler {
	server := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if clean == "" || strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		info, err := fs.Stat(fsys, clean)
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		server.ServeHTTP(w, r)
	})
}
