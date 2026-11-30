# CLAUDE.md

This file provides guidance to coding agents working in this repository.

## Read these first

- @WORKFLOW.md — binding rules for agents: priorities, the `agent` environment, checks, versioning, git workflow.
  Follow it exactly.
- @TOOLING.md — when to build a tool instead of running shell commands, and how a tool should behave.
- `PORTING.md` — the plan for porting Sjantolin from CoffeeScript/Node/MongoDB to Go/SQLite: package layout, route and code mapping, design decisions, phases, and known quirks.
  Read the relevant section before changing a rule.

## What this repository is

Sjantolin (`github.com/playbymail/sjantolin`) is a fork of `github.com/JohnJuraz/shintolin-1` (a CoffeeScript/Express/MongoDB/Pug/Stylus port of Shintolin) being ported to a single Go binary following the architecture and conventions of `../shintolin`.

Current status:
- **Phase 1 (Skeleton):** Done (`go.mod`, `version.go`, `internal/cerrs`, `internal/dotenv`, `internal/web` static/CSS assets, `cmd/sjantolin`).
- **Phase 2 (Static data, schema, and store):** Done (`internal/data` with full cross-reference validation and embedded `shintolin.tsv`, `internal/store` SQLite schema and queries via `zombiezen.com/go/sqlite`, `internal/game` clock/RNG/coords/bootstrap, and `initdb` / `bootstrap` subcommands).
- **Phase 3 (Accounts, sessions, and website pages):** Done (embedded release notes and SotG Markdown rendered via `goldmark`, account registration/authorization in `internal/game`, server-side sessions, per-IP rate limiting, `track_hits`, `http.CrossOriginProtection`, and `/`, `/login`, `/logout`, `/register`, `/reset-password`, `/updates`, `/faq`, `/discord`, `/sotg/2015-07-17` handlers and templates).
- **Phase 4 (Read-only game view):** Done (`internal/game` weight/encumbrance/recovery/movement-cost/recipe/action calculations, typed `MessagePayload`, `LoadGameView`, `internal/store` rect/dazed/revivable/broadcast queries, and `GET /game` + banned/dazed/exterior/interior templates with all 75 chat/event message templates).
- **Phase 5 (Actions, movement, chat, and skills):** Done (all 25 game actions, 8-direction + enter/exit movement, `/game/chat` GET/POST with all 6 chat volumes, `/game/settle` GET/POST, `/game/skills` GET + buy/sell, per-character move/action/attack-building cooldowns, and unit + handler tests).
- **Phase 6 (Ticks and scheduler):** Done (all 14 active tick jobs across `ap`, `hourly`, and `day` in `internal/game/ticks.go`, UTC wall-clock `game.Scheduler` with fresh-DB seeding and at-most-once downtime catch-up wired into `serve`, `sjantolin tick <ap|hourly|day>` CLI subcommand, and deterministic fixed-clock/seeded tick, scheduler, store, and CLI tests).
- **Phase 7 (Remaining pages, manage app, and admin/dev tools):** Done (`/profile/{slug}` view/edit, `/settlements/{slug}` view/edit/vote/evict/promote/leave, `/rankings/{metric}` all 14 metrics, `/ip/{ip}`, `/game/map` 9x9, `/game/terrains`, `/game/dev` + all dev actions and possess/unpossess, `/manage/map` + `/manage/api/*`, `/manage/allchat`, and `sjantolin admin` CLI subcommands `set-dev`, `unset-dev`, `change-password`, `grant-badge`, `ban`, `unban`).
- **Phase 8 (Play subcommand, verification, and cutover):** Done (`cmd/sjantolin/play.go` JSONL-in/JSONL-out CLI driver aligned with `../shintolin` and enhanced with structured assertions and `dev` cheats, `scripts/dev-map.jsonl` 6,180-tile map, cheat-free `scripts/playthrough.jsonl` tested across all 4 seasons and multiple seeds, `scripts/playthrough-features.jsonl`, `PLAYTHROUGH.md`, `cmd/sjantolin/README.md`, `tools/traceability` verifying all 195 tracked CoffeeScript files as ported or waived, `coffeescript-original` tag, removal of legacy CoffeeScript/Node/Pug/Stylus/Docker files, and updated `README.md`).

## Commands

```sh
go vet ./...
go test ./...
go test ./internal/dotenv -run TestName          # a single test
go test ./internal/game -run '^$' -fuzz '^FuzzEngine$' -fuzztime 10m -fuzzminimizetime 5s # fuzz the engine (also FuzzSlugify, FuzzValidateHTTPURL, FuzzDecodeMessagePayload; FuzzRenderMarkdown in ./internal/web; FuzzPlay in ./cmd/sjantolin)
go run ./cmd/sjantolin version                   # print version (needs no -env)
go run ./cmd/sjantolin -env agent initdb         # create database tables; safe to repeat
go run ./cmd/sjantolin -env agent bootstrap      # load shintolin.tsv and create the developer named by $SJANTOLIN_BOOTSTRAP_* (.env.agent, .env.agent.local)
go run ./cmd/sjantolin -env agent tick ap        # run one tick group (ap, hourly, or day)
go run ./cmd/sjantolin -env agent admin set-dev Ecce # manage accounts (set-dev, unset-dev, change-password, grant-badge, grant-ap, ban, unban)
go run ./cmd/sjantolin -env agent play -db :memory: -no-cheats scripts/dev-map.jsonl scripts/playthrough.jsonl # organic playthrough
go run ./cmd/sjantolin -env agent backup tmp/backup.db # copy the database safely while serving
go run ./cmd/sjantolin -env agent                # serve; always -env agent
```

Both `go vet ./...` and `go test ./...` must pass before committing any change to Go code, `go.mod` or `go.sum`, and such a commit must also bump `version.go`.
Build outputs and scratch files go under `tmp/` (create it with `mkdir -p tmp`), never the repository root.

## Deployment

`DEPLOY.md` describes the production server (sjantolin.pbbgaming.com) and `deploy/deploy.sh`, which builds, installs, and replaces the old Shintolin service there.
Deploying changes a live server; run `deploy/deploy.sh` only when the user asks.

## The CoffeeScript original

The CoffeeScript source was the specification of the port and is preserved at git tag `coffeescript-original` (verified via `tools/traceability` before cutover).
Surprising behavior found in the CoffeeScript is recorded in `PORTING.md` section 7 with a decision.

## The Go port

Layout (`PORTING.md` section 2): `cmd/sjantolin`, then `internal/cerrs`, `internal/dotenv`, `internal/data`, `internal/store`, `internal/game` (rules; no HTTP, no SQL strings), `internal/web` (handlers, templates, static files).
`game` depends on `data` and `store`; `web` depends on `game`.

Conventions to keep:

- A Go function ported from CoffeeScript names its source file in a `Coffee:` line of its doc comment (e.g., `Coffee: commands/move.coffee`).
- Surprising CoffeeScript behavior is recorded in `PORTING.md` section 7 with a decision.
  Fix crashes and security holes; preserve anything that affects game balance.
- The clock and random source are injected, so tests run with a fixed time and seed.
- Preserve existing URL paths (`/`, `/game`, `/game/actions/...`, `/manage/...`, `/css/...`, etc.) so links, CSS, and client JS work unchanged.
- Sentinel errors are untyped constants of type `cerrs.Error` (see `internal/dotenv` for the pattern).
- Use `zombiezen.com/go/sqlite` for SQLite storage (`store.Open(store.Memory)` for in-memory tests/scripts), with all times stored as Unix UTC seconds passed from Go.
- `http.CrossOriginProtection` wraps the mux; every state-changing endpoint must be a `POST`.
- Markdown (bios, settlement descriptions, release notes, SotG) is rendered with `github.com/yuin/goldmark` with raw HTML disabled.
- Go files start with the copyright and `SPDX-License-Identifier: AGPL-3.0-or-later` header used in `version.go`.

Environment files are loaded by `internal/dotenv`, highest precedence first: `.env.{env}.local`, `.env.local`, `.env.{env}`, `.env`.
The real process environment always wins, and a variable that is already set is never overwritten.
Settings use the `SJANTOLIN_` prefix.
