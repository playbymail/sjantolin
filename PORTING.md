# Porting Sjantolin from CoffeeScript + MongoDB to Go

A plan for replacing the Node.js / CoffeeScript / Express / MongoDB / Pug / Stylus application (`github.com/JohnJuraz/shintolin-1`, itself a fork of Troy Goode's Node.js port of Shintolin) with a single Go binary that serves the website, game, and management tools, runs the periodic ticks, and owns the SQLite database.

This port follows the same architecture, tooling, and conventions established in `../shintolin` (`cerrs`, `dotenv`, `zombiezen.com/go/sqlite`, stdlib `net/http` + `html/template`, `embed`, injected clock and RNG, and phased delivery with tests).

## 1. Where we start

| Piece | Files | Size | Notes |
|---|---|---|---|
| Entry points & core | `server.js`, `clock.js`, `time.js`, `config.coffee`, `db.coffee`, `skill_tree.coffee` | 6 files, 311 lines | Express cluster, `node-schedule` cron runner, 12-day year calendar, MongoDB connection, indented skill tree |
| Static game data | `data/{badges,buildings,creatures,items,regions,skills,terrains}/` | 205 `.coffee` files + `_tree.txt`, ~5,356 lines | 4 badges, 25 buildings, 15 creatures, 57 items, 6 regions (plus 13 archived in `regions-old/`), 40 skills, 58 terrains (including `_interior_*` and `_exterior_*`); includes small rule callbacks |
| Actions | `data/actions/*.coffee` | 27 files (25 actions + `_default` + `index`) | Action availability, form labels, and `execute` handlers |
| Commands | `commands/**/*.coffee` | 71 files, 2,680 lines | State mutations (`attack`, `move`, `craft`, `create_*`, `give/*`, `take/*`, `use/*`, `send_message*`, settlement commands, etc.) |
| Queries | `queries/**/*.coffee` | 57 files, 817 lines | Read queries, loot table evaluation, recovery/weight/cost/broken calculations, 14 rankings |
| Web apps | `apps/{website,game,manage}/{app,middleware,routes}/*.coffee` | 35 files, 1,955 lines | Three mounted Express apps: `/` (website), `/game` (game), `/manage` (developer map editor & chat log) |
| Templates | `apps/{website,game,manage}/views/**/*.pug` | 116 `.pug` files, 3,196 lines | 16 website views, 22 game views, 75 structured chat/event message partials, 3 manage views |
| Styles & assets | `apps/assets/stylus/**/*.styl`, `apps/assets/public/` | 9 `.styl` files + Bootstrap 3.3.5, jQuery, FlipClock, Freckle Face font, tile/parchment images, client JS | Compiled to 6 CSS endpoints |
| Ticks | `bin/tick_{ap,hourly,day,hunger}/*` | 20 scripts, 1,010 lines | 10-minute AP/creature tick, hourly tick, daily tick (includes hunger); `tick_hunger` is an empty stub |
| Content & maps | `data/release-notes/**/*.md`, `data/sotg/2015-07-17.md`, `data/map-backups/*.tsv` | 84 release notes, 1 SotG post, `bootstrap.tsv` (167 lines), `shintolin.tsv` (4,466 lines) | Embedded Markdown content and TSV world maps |
| Admin / Dev / Cleanup | `bin/admin/*`, `bin/dev/*`, `bin/cleanup/*` | 33 scripts | Admin password/badge CLI, bootstrap scripts, one-off MongoDB cleanup scripts |
| Tests | `test/coords_in_circle_around.coffee`, `test/recipes.coffee` | 2 files, 142 lines | Circle coordinate geometry and recipe cross-reference validation |

Not ported: `bin/cleanup/*` (one-off MongoDB data fixes from historical migrations), `data/regions-old/*` (archived old map regions), `bin/tick_day/backuphunger` and `bin/tick_day/hungertest` (scratch scripts not invoked by `_tick`), `apps/website/app.js` (old shim), `docker-compose.yml`, `Procfile`, `.eslintrc`, `package*.json`, and `upstream`.

The CoffeeScript code relies on Node 12, `coffee-script` 1.x / `coffeescript` 2.x, `mongodb` 3.x / `mongolian`, and `connect-stylus`. Like `../shintolin`, this is a careful read-and-translate port verified with comprehensive unit, store, handler, and scripted playthrough tests.

## 2. Target

- One binary, `sjantolin`, using Go standard library `net/http` (with Go 1.27 method+path `ServeMux` patterns and `http.CrossOriginProtection`) and `html/template`. No web framework.
- Minimal dependencies matching `../shintolin`:
  - `github.com/joho/godotenv` (wrapped by `internal/dotenv`)
  - `github.com/maloquacious/semver` (used by `version.go`)
  - `golang.org/x/crypto` (bcrypt password hashing)
  - `zombiezen.com/go/sqlite` (pure-Go SQLite via `modernc.org/sqlite`)
  - `github.com/yuin/goldmark` (GFM Markdown rendering for bios, settlement descriptions, release notes, and SotG)
- Subcommands: `serve` (default), `initdb`, `bootstrap`, `tick <ap|hourly|day>`, `admin <...>`, `play`, `version`.
- Ticks run inside `serve` on a wall-clock UTC scheduler recorded in a `ticks` table; no external cron or `clock.js`.
- Static game data, templates, release notes, SotG, maps, compiled CSS, fonts, images, and client JS are embedded with `embed`, so deployment is one binary plus one SQLite database.
- All URL paths from the Express apps (`/`, `/login`, `/logout`, `/register`, `/profile/{slug}`, `/settlements/{slug}`, `/rankings/{metric}`, `/game`, `/game/move/{dir}`, `/game/actions/{key}`, `/game/chat`, `/game/skills`, `/game/map`, `/game/settle`, `/game/terrains`, `/game/dev`, `/manage/map`, `/manage/allchat`, `/manage/api/...`) are preserved so links, bookmarks, client JS (`game.js`, `page.js`, `manage/map.js`), and styles work unchanged.

### Layout

```
version.go                semver.Version literal bumped on every Go change
cmd/sjantolin/            CLI entry point: serve, initdb, bootstrap, tick, admin, play, version
internal/cerrs/           constant sentinel error type (cerrs.Error)
internal/dotenv/          environment file loader (.env.{env}.local -> .env)
internal/data/            typed static game data (badges, buildings, creatures, items, regions, skills, skill tree, terrains), embedded content/maps, validation
internal/store/           SQLite via zombiezen.com/go/sqlite: schema.sql, View/Update transactions, one file per domain table
internal/game/            game rules: calendar/clock, RNG, queries, commands, actions, ticks, scheduler (no HTTP, no SQL strings)
internal/web/             HTTP handlers, sessions, rate limiting, Markdown helper, view models, templates, static assets
internal/web/templates/   html/template files (website, game, chat partials, manage)
internal/web/static/      embedded public assets and compiled CSS
scripts/                  development map and scripted playthrough (.jsonl)
tools/                    reusable Go developer tools (traceability, map helpers, etc.)
```

Dependency direction: `store` depends on `cerrs`; `game` depends on `cerrs`, `data`, and `store`; `web` depends on `cerrs`, `data`, `game`, and `store`. Nothing in `game` imports `net/http`.

## 3. Decisions confirmed

1. **Database: SQLite via `zombiezen.com/go/sqlite`.**
   Replaces MongoDB (`characters`, `tiles`, `settlements`, `chat_messages`, `hits`, `sessions`). Keeps the single-binary goal with zero external services. No live MongoDB migration is needed; worlds are initialized via `initdb` + `bootstrap` (loading `data/map-backups/bootstrap.tsv` or `shintolin.tsv`).
2. **Markdown rendering: `github.com/yuin/goldmark`.**
   Used with GFM extensions (tables, strikethrough, autolinks, hard wraps matching `marked` options) and HTML sanitization (default goldmark behavior drops raw HTML, preventing XSS in character bios and settlement descriptions). Release notes (`data/release-notes/**/*.md`) and State of the Game (`data/sotg/2015-07-17.md`) are embedded and rendered through the same Markdown renderer.
3. **reCAPTCHA: dropped.**
   `/register` no longer calls Google's reCAPTCHA API. Instead, use in-memory IP rate limiting on auth/registration endpoints plus Go's `http.CrossOriginProtection` on all mutating POST routes, matching `../shintolin`.
4. **CSS / Stylus: pre-compiled static CSS.**
   The 9 small `.styl` files compile to 6 static `.css` files stored under `internal/web/static/css/` and served at their original paths (`/css/default.css`, `/css/apps/website.css`, `/css/apps/page.css`, `/game/css/game.css`, `/game/css/game2.css`, `/game/css/tiles.css`). No Node/Stylus runtime is needed.
5. **Quirks: fix crashes and security bugs, preserve game balance.**
   Every surprising behavior found in the CoffeeScript source is documented in section 7 with the decision taken.
6. **Environment prefix: `SJANTOLIN_`.**
   Settings (`SJANTOLIN_HOST`, `SJANTOLIN_PORT`, `SJANTOLIN_DATABASE`, `SJANTOLIN_TRUST_PROXY`, `SJANTOLIN_PUBLIC_URL`, `SJANTOLIN_FILES_DIR`, `SJANTOLIN_FORCE_SEASON`) follow the exact conventions of `SHINTOLIN_` in `../shintolin`, selected via `-env` / `PBEM_ENV`.

## 4. Mapping

### 4.1 Routes

#### Website (`/`)
| Old | Handler | Auth | Notes |
|---|---|---|---|
| `GET /` | `GET /{$}` | none | Counts, open settlements selector, newest players, latest release note, registration form |
| `GET /updates` | `GET /updates` | none | All release notes rendered from embedded Markdown |
| `GET /faq` | `GET /faq` | none | Static FAQ template |
| `GET /discord` | `GET /discord` | none | Discord link page |
| `GET /sotg/2015-07-17` | `GET /sotg/2015-07-17` | none | Embedded State of the Game Markdown |
| `GET /login` | `GET /login` | none | Login form (`email` + `password`) |
| `POST /login` | `POST /login` | none (rate-limited) | Bcrypt verification, creates server-side session |
| `GET /reset-password` | `GET /reset-password` | none | Informational password reset page |
| `GET /logout` | `POST /logout` | session | Destroys server-side session, clears cookie |
| `POST /register` | `POST /register` | none (rate-limited) | Validates name/email/password, creates character, spawns at open settlement or random spawnable tile, logs in |
| `GET /profile/:slug` | `GET /profile/{slug}` | view: none | Character profile, Markdown bio, badges, settlement, hits (dev only) |
| `POST /profile/:slug` | `POST /profile/{slug}` | owner or dev | Updates bio, image URL, title badge, email, password |
| `GET /settlements/:slug` | `GET /settlements/{slug}` | view: none | Settlement overview, active members, vote counts, settlement chat (dev only) |
| `POST /settlements/:slug` | `POST /settlements/{slug}` | leader or dev | Edits settlement profile, titles, open/closed status |
| `POST /settlements/:slug/vote` | `POST /settlements/{slug}/vote` | full member | Votes for a non-provisional settlement member |
| `POST /settlements/:slug/evict` | `POST /settlements/{slug}/evict` | leader | Evicts a provisional member |
| `POST /settlements/:slug/promote` | `POST /settlements/{slug}/promote` | leader | Promotes a provisional member to full status |
| `POST /settlements/:slug/leave` | `POST /settlements/{slug}/leave` | member | Leaves settlement |
| `GET /rankings`, `GET /rankings/:metric` | `GET /rankings`, `GET /rankings/{metric}` | none (`active`, `alive`, `inactive` dev-only) | 14 ranking metrics (player & settlement) |
| `GET /ip/:ip` | `GET /ip/{ip}` | developer | IP hit log across characters |

#### Game (`/game`)
| Old | Handler | Auth | Notes |
|---|---|---|---|
| `GET /game` | `GET /game`, `GET /game/` | player | Main screen: 5x5 map, top/bottom stats, flavor, tabbed actions (self/target/location/building), chat & event feed |
| `POST /game/move/enter` | `POST /game/move/enter` | player | Enter building (`z=0` -> `z=1`) |
| `POST /game/move/exit` | `POST /game/move/exit` | player | Exit building (`z=1` -> `z=0`) |
| `POST /game/move/:direction` | `POST /game/move/{direction}` | player | Move `nw/n/ne/w/e/sw/s/se` on `z=0` |
| `POST /game/actions/:action_key` | `POST /game/actions/{action_key}` | player | Dispatches 25 actions (`attack_building`, `attack_player`, `build`, `chop`, `craft`, `dig`, `drop`, `field_harvest`, `field_sow`, `field_water`, `fill`, `give_building`, `give_player`, `kick_out`, `quarry`, `repair`, `revive_self`, `sacrifice`, `search`, `settlement_join`, `settlement_kick`, `take_building`, `use_player`, `use_self`, `write`) |
| `GET /game/chat` | `GET /game/chat` | player | Paginated chat & event history (25/page) |
| `POST /game/chat` | `POST /game/chat` | player | Parses `/say`, `/shout`, `/whisper` (`/w`, `/t`, `/tell` `@name`), `/emote` (`/me`), `/ooc`, `/settlement` (`/g`) |
| `GET /game/skills` | `GET /game/skills` | player | 4-tree skill browser |
| `POST /game/skills/buy/:skill_id` | `POST /game/skills/buy/{skill_id}` | player | Buy skill if prereqs, level cap (18), and XP met |
| `POST /game/skills/sell/:skill_id` | `POST /game/skills/sell/{skill_id}` | player | Unlearn leaf skill |
| `GET /game/map` | `GET /game/map` | player | 9x9 map; people/creatures visible with `tracking` |
| `GET /game/settle` | `GET /game/settle` | player | Settlement founding requirements check |
| `POST /game/settle` | `POST /game/settle` | player | Found settlement with totem pole |
| `GET /game/terrains` | `GET /game/terrains` | player | Terrain reference table |
| `GET /game/dev` & dev actions | `GET /game/dev`, `POST /game/dev/*` | developer | Dev tools: replenish AP/HP, daze, destroy, ban/unban, remove player, announce, teleport, spawn creature, paint, possess/unpossess, materialize item, construct building |

#### Manage (`/manage`)
| Old | Handler | Auth | Notes |
|---|---|---|---|
| `GET /manage` | `GET /manage`, `GET /manage/` | developer | Redirects to `/manage/map` |
| `GET /manage/map` | `GET /manage/map` | developer | Interactive full-world map editor (`manage/map.js`) |
| `GET /manage/api/map` | `GET /manage/api/map` | developer | JSON list of non-default tiles |
| `POST /manage/api/map` | `POST /manage/api/map` | developer | Paint or create tile (`x`, `y`, `terrain`, `region`) |
| `GET /manage/api/map/metadata` | `GET /manage/api/map/metadata` | developer | JSON terrains, regions, settlements |
| `GET /manage/api/map.tsv` | `GET /manage/api/map.tsv` | developer | TSV export of non-default tiles |
| `GET /manage/allchat` | `GET /manage/allchat` | developer | Paginated social chat audit grouped by `tx` (50/page) |

#### Static & Health
| Path | Source | Notes |
|---|---|---|
| `GET /healthz` | handler | Plain `ok\n` health probe |
| `GET /css/{path...}` | `internal/web/static/css/` | `default.css`, `apps/website.css`, `apps/page.css` |
| `GET /game/css/{file}` | `internal/web/static/css/` | `game.css`, `game2.css`, `tiles.css` |
| `GET /favicon.ico`, `/game/favicon.ico`, `/manage/favicon.ico` | `internal/web/static/favicon.ico` | Favicon |
| `GET /bootstrap-3.3.5-dist/{path...}`, `/flipclock/{path...}`, `/fonts/{path...}`, `/images/{path...}`, `/js/{path...}`, `/manage/{file}`, `/tiles/{file}`, `/pbbgsite-b95d8094.txt` | `internal/web/static/` | Embedded static files from `apps/assets/public/` (directory listings blocked) |

### 4.2 Code

| CoffeeScript | Go |
|---|---|
| `data/{badges,buildings,creatures,items,regions,skills,terrains}/*.coffee`, `skill_tree.coffee` | `internal/data/` typed structs, skill tree builder, startup cross-reference validator |
| `db.coffee`, MongoDB collections (`characters`, `tiles`, `settlements`, `chat_messages`, `hits`, `sessions`) | `internal/store/` SQLite schema (`schema.sql`), `View`/`Update` transactions, typed row structs and queries |
| `time.js`, `config.coffee` (`now()`) | `internal/game/clock.go` injected clock, season/month/year calculation (origin 2009-03-16 UTC) |
| `queries/*.coffee`, `queries/rankings/*.coffee` | `internal/game/rules.go`, `internal/game/loot.go`, `internal/game/rankings.go` + `internal/store/` queries |
| `commands/**/*.coffee` | `internal/game/cmd_*.go` (move, combat, craft, items, messages, settlements, skills, dev) |
| `data/actions/*.coffee` | `internal/game/actions_*.go` (`AvailableActions` + `ExecuteAction`) |
| `bin/tick_{ap,hourly,day}/*`, `clock.js` | `internal/game/ticks.go` + `internal/game/scheduler.go` |
| `bin/dev/bootstrap*`, `bin/admin/*` | `cmd/sjantolin/` subcommands (`bootstrap`, `admin`, `tick`, `initdb`, `play`) |
| `apps/{website,game,manage}/**` | `internal/web/` handlers, view models, `html/template` files |

## 5. Design notes

### 5.1 Static data
Unlike Ruby Shintolin's single literal `$Data` hash, `sjantolin` defines its static game objects across ~205 small `.coffee` modules that combine declarative properties with lightweight functions (e.g., `accuracy(attacker, target, tile)`, `damage(...)`, `build(character, tile)`, `repair(...)`, `recovery(...)`, `search_odds(character, tile)`, `describe(tile)`, `grow(tile)`, `shrink(tile)`, `attacked(...)`, `loot(...)`, `is_habitable(...)`, `exterior(character, tile)`, `actions(character, tile)`).

In Go (`internal/data`):
- Static properties (IDs, names, plurals, tags, weights, HP, sizes, interiors, upgrades, weapon classes, break odds, skill tree) live in strongly typed structs loaded and validated at startup (`data.Load()`).
- The small rule functions are represented either as declarative data (e.g., skill bonus tables, seasonal descriptions/styles/growth odds, loot tables, recipes) where uniform, or as pure typed Go functions on the data definitions where custom logic exists (such as `gate` exterior switching open/closed, `totem` build redirect, `beehive` behavior, etc.) taking read-only context structs and an injected RNG/clock.
- Startup validation (`internal/data/validate.go`) checks every cross-reference (ingredients, tools, upgrades, interior/exterior terrains, skills in `_tree.txt`, region spawn creatures, badges) — subsuming `test/recipes.coffee` and catching typos at startup.
- Static data is strictly immutable after `Load()`.

### 5.2 Requests, concurrency, and transactions
- Replace Express middleware globals (`req.character`, `req.tile`, `req.actions`, `req.time`) and in-memory `last_action` / `last_move` maps with a per-request `game.Turn` (holding `*store.Tx`, `*data.Data`, injected clock, injected `*game.Rand`, and actor ID) plus a clean per-character cooldown tracker in `internal/web` (or `game`).
- Every state-changing request and every tick runs inside a single `Store.Update` transaction serialized by `Store`'s writer mutex, eliminating the multi-collection partial-update races present in the MongoDB code (such as `teleport` updating `characters` and `tiles.people` separately, or `create_settlement` updating `tiles`, `settlements`, and `characters` in three steps).
- Read-only pages use `Store.View` for a consistent snapshot without blocking on writers.

### 5.3 Database schema (MongoDB -> SQLite)
Normalized SQLite tables in `internal/store/schema.sql`, using integer primary keys (plus unique slugs/coords) and Unix UTC timestamps (seconds):
- `characters`: players and creatures (`is_creature`, `creature_type`, `slug`, `name`, `email`, `password_hash`, `x`, `y`, `z`, `hp`, `hp_max`, `ap_hundredths` or `REAL` — note AP recovers by `recovery/60 * 10 = 0.5` AP per 10-minute tick and can be fractional, so store as integer thousandths or tenths/hundredths; let's use integer `ap_milli` = AP * 1000 so `3.0/6 = 0.5`, `3.5/6 = 0.583`, etc. stay exact and deterministic!), `recovery_milli`, `hunger`, `last_action`, `last_death`, `last_revived`, `created`, `level`, `level_{crafter,warrior,herbalist,wanderer}`, `xp_{crafter,warrior,herbalist,wanderer}`, `kills`, `frags`, `deaths`, `revives`, `bio`, `image_url`, `title`, `settlement_id`, `settlement_joined`, `settlement_provisional`, `developer`, `banned`, `overuse` (if any).
- `character_skills`: `(character_id, skill_id)` primary key.
- `character_items`: `(character_id, item_id, count)` primary key `(character_id, item_id)`.
- `character_badges`: `(character_id, badge_id, granted_at)` primary key `(character_id, badge_id)`.
- `tiles`: `(x, y, z)` primary key, `terrain`, `region`, `building`, `hp`, `hq`, `writing`, `search_count`, `crop`, `crop_growth`, `settlement_id`, `gate_open`, `extra_json` (if any building-specific metadata exists; audited in Phase 2).
- `tile_items`: `(x, y, z, item_id, count)` primary key `(x, y, z, item_id)` — replaces embedded `tile.items`.
- Note on `tile.people`: Instead of denormalizing `people[]` arrays onto `tiles` (which caused drift bugs in MongoDB — see `bin/cleanup/reset_character_locations`), query `characters` directly by indexed `(x, y, z)`!
- `settlements`: `id`, `slug`, `name`, `motto`, `open`, `description`, `website_url`, `image_url`, `x`, `y`, `region`, `radius`, `founded`, `destroyed`, `founder_id`, `leader_id`, `leader_title`, `member_title`, `provisional_title`, `favor`.
- `settlement_members`: `(settlement_id, character_id, joined, provisional, voting_for_id)` — replaces embedded `settlement.members[]` and stays atomically consistent with `characters.settlement_id`.
- `chat_messages`: `id`, `tx`, `type`, `sender_id`, `sender_name`, `sender_slug`, `recipient_id`, `volume`, `text`, `sent`, `payload_json` (structured metadata for the 75 event templates).
- `hits`: `(character_id, ip, date_key)` primary key, `hits`, `last_access`.
- `sessions`: `token_hash` primary key, `character_id`, `possessor_id` (nullable, for dev possess/unpossess), `developer`, `expires_at`.
- `ticks`: `name` primary key, `last_run` (Unix timestamp of last completed boundary).

### 5.4 Templates & XSS safety
- Port the Pug views into Go `html/template` files under `internal/web/templates/`, keeping Bootstrap 3 markup and CSS classes identical so the compiled stylesheets and `game.js` / `page.js` / `manage/map.js` work without redesign.
- Structured chat/event messages (`apps/game/views/game/chat/*.pug`, 75 templates) are rendered via named templates from typed payload structs — `html/template` escapes every player-supplied string automatically.
- Markdown (character bios, settlement descriptions) is rendered through `goldmark` with unsafe HTML disabled.
- Profile/settlement `image_url` and `website_url` are validated to allow only `http://` and `https://` schemes.

### 5.5 Auth, sessions, CSRF, and rate limits
- Passwords hashed with `bcrypt` (`golang.org/x/crypto/bcrypt`), matching existing `bcrypt` usage in `sjantolin`.
- Server-side random session tokens stored as SHA-256 hashes in `sessions` (`HttpOnly`, `SameSite=Lax`, `Secure` when HTTPS / behind `-trust-proxy` with `X-Forwarded-Proto: https`).
- `http.CrossOriginProtection` wraps the entire mux to guard all POST requests against CSRF; no hidden `_csrf` tokens needed.
- Every state-changing route must be POST:
  - Dev mutating routes (`/game/dev/replenish-ap`, `/game/dev/replenish-hp`, `/game/dev/daze`) become POST (with button forms in `dev.html`).
  - `/logout` becomes POST (with nav form, or safe handling documented in Phase 3).
- In-memory login/registration rate limiter per client IP (`-trust-proxy` for `X-Forwarded-For`), replacing Google reCAPTCHA.

### 5.6 Ticks and scheduler
| Group | Schedule (UTC) | Tasks |
|---|---|---|
| `ap` | Every 10 minutes (`:00, :10, :20, :30, :40, :50`) | `recover_ap`, `move_creatures` |
| `hourly` | Every hour (`:00`) | `check_settlement_membership`, `diminish_campfires`, `drown` |
| `day` | Daily (`00:00`) | `hold_elections`, `grow_fields`, `restore_search_odds`, `spawn_creatures`, `grow_tiles`, `rot_food`, `storms`, `decay_dropped_items`, `hunger` |

The scheduler wakes on each 10-minute boundary, runs any due group inside its own `Store.Update` transaction, and records the boundary in `ticks`. Missed ticks during downtime run at most once on startup; a brand-new database initializes `ticks` to the current boundary so a fresh world doesn't immediately storm or starve. `sjantolin tick <ap|hourly|day>` runs a group on demand.

## 6. Phases

Each phase ends with passing `go vet ./...` and `go test ./...`, a version bump in `version.go`, and runnable functionality.

1. **Skeleton.** *(Done.)*
   `PORTING.md`, `WORKFLOW.md`, `TOOLING.md`, `CLAUDE.md`, `go.mod`, `version.go`, `internal/cerrs`, `internal/dotenv`, compiled CSS from Stylus, embedded `apps/assets/public/` static files, `cmd/sjantolin` (`serve`, `version`) serving `/healthz` and all static/CSS URLs, with tests.
   *Done when:* `go vet ./...` and `go test ./...` pass, and all CSS, fonts, JS, and tile images load from the Go server.
2. **Static data, schema, and store.** *(Done.)*
   Port `data/` (badges, buildings, creatures, items, regions, skills, skill tree, terrains) + cross-reference validator, `internal/store` SQLite schema (`schema.sql`) and CRUD/query methods, `initdb` and `bootstrap` subcommands (loading `shintolin.tsv`), and `time.js` calendar + `coords_in_circle_around` geometry tests.
   *Done when:* all static data validates, recipe tests pass, store tests pass against temporary/in-memory SQLite, and `bootstrap` populates a playable world.
3. **Accounts, sessions, and website pages.** *(Done.)*
   Website layout, `/`, `/login`, `/logout`, `/register`, `/reset-password`, `/updates` (release notes), `/faq`, `/discord`, `/sotg/2015-07-17`, rate limiting, `track_hits`, `http.CrossOriginProtection`.
   *Done when:* a player can register, log in, log out, and browse all public website pages.
4. **Read-only game view.** *(Done.)*
   `/game` rendering (5x5 map grid, terrain/building resolution, top/bottom stats, flavor, encumbrance, hunger debuff, recovery calculation, available action menus, chat/event feed with all 75 message templates).
   *Done when:* a logged-in player sees the complete game screen for their exterior/interior tile.
5. **Actions, movement, chat, and skills.** *(Done.)*
   Ported in dependency-ordered batches with unit + handler tests:
   1. Movement (`enter`, `exit`, 8 directions) and `search`, `drop`, `give_player`, `give_building`, `take_building`
   2. Chat (`/game/chat` GET/POST: say, shout, whisper, emote, ooc, settlement) and `write`
   3. Combat (`attack_player`, `attack_building`, creatures, frags, loot) and `use_self`, `use_player` (food, heal, revive, ocarina), `revive_self`
   4. Crafting & building (`craft`, `build`, `repair`, `chop`, `quarry`, `sacrifice`)
   5. Farming (`dig`, `fill`, `field_sow`, `field_water`, `field_harvest`)
   6. Settlements (`settle` GET/POST, `settlement_join`, `settlement_kick`, `kick_out`)
   7. Skills (`/game/skills` GET, buy, sell)
   *Done when:* every action, move, chat mode, and skill operation works and is tested.
6. **Ticks and scheduler.** *(Done.)*
   All 14 active tick jobs (`ap`, `hourly`, `day`), `game.Scheduler`, and `sjantolin tick <ap|hourly|day>`.
   *Done when:* every tick job has deterministic fixed-clock/seeded tests and scheduler restart behavior is tested.
7. **Remaining pages, manage app, and admin/dev tools.** *(Done.)*
   `/profile/{slug}` (view/edit), `/settlements/{slug}` (view/edit/vote/evict/promote/leave), `/rankings/{metric}` (all 14 metrics), `/ip/{ip}`, `/game/map` (9x9), `/game/terrains`, `/game/dev` (all dev actions + possess/unpossess), `/manage/map` + `/manage/api/*`, `/manage/allchat`, and CLI `sjantolin admin` subcommands (`set-dev`, `unset-dev`, `change-password`, `grant-badge`, `ban`, `unban`).
   *Done when:* every route in section 4.1 is served and tested.
8. **Play subcommand, verification, and cutover.** *(Done.)*
   Add `sjantolin play` scripted game runner (`scripts/playthrough.jsonl` + `PLAYTHROUGH.md`), build and run traceability tool verifying every CoffeeScript command/query/action/route/tick is ported or waived, tag `coffeescript-original`, remove CoffeeScript/Node/Pug/Stylus/Docker files, and update `README.md`.

## 7. Known quirks

Tracked as CoffeeScript files are read and translated.

Fix (bugs, crashes, security):
- `bin/tick_hourly/drown` line 48 calls `db.character().updateOne(...)` instead of `db.characters()`, crashing when a player drowns to 0 HP (and would have double-incremented `deaths` since `update_character_hp` already increments `deaths`). Fixed: `TickDrown` updates HP via `UpdateCharacterHP` (recording `last_death` and incrementing `deaths` once).
- `bin/tick_day/hold_elections` has broken CoffeeScript indentation after `return cb() unless settlement.population > 0`, never calls its defined `filter_inactive_members`, and crashes if `candidates` is empty. Fixed: properly filter active members, handle empty candidate lists and vacant leader seats cleanly, and only send election notices when leadership changes.
- `bin/tick_hourly/diminish_campfires` and `bin/tick_day/storms` passed `sender = null` to `send_message_coords`, which `send_message_all` silently dropped. Fixed: `game.SendMessageAll` supports `sender == nil` system/environmental notifications.
- `bin/tick_day/hunger` did not filter out wildlife creatures (`creature: {$exists: false}`). Fixed: `TickHunger` queries only living active player characters (`is_creature = 0`).
- `apps/game/routes/dev.coffee` mutates state via `GET` on `/dev/replenish-ap`, `/dev/replenish-hp`, and `/dev/daze`, and `/logout` uses `GET`. Fixed: make mutating routes `POST` under `http.CrossOriginProtection`.
- `apps/manage/routes/allchat.coffee` declares `(req, res, err)` instead of `(req, res, next)` and calls `next err` in `.catch`, crashing on error. Fixed in Go error handling.
- `apps/website/routes/profile.coffee` and `settlement.coffee` accept arbitrary URLs in `image_url` / `website_url`. Fixed: restrict to `http`/`https`, and (issue #7) require the host to be a plausible hostname, IPv4 address, or bracketed IPv6 literal with an optional numeric port, so values like `http://<script>` are refused.
- `apps/game/views/game/actions-self.pug` (and the give/take forms) rendered one `<option>` per unit of the largest stack, and `apps/game/routes/dev.coffee` `materialize` had no quantity limit, so one large stack made `/game` exhaust server memory (issue #6). Fixed: the quantity dropdowns list 1–100, then 1-2-5 steps (200, 500, 1000, …), then the full stack, at most about 160 options; `game.DevMaterializeItem` refuses quantities above `MaxMaterializeQuantity` (10,000).
- `bin/tick_day/rot_food` and `decay_dropped_items` drew one random number per unit, so the day tick (a single write transaction) took time proportional to the largest stacks (issue #8). Fixed without changing balance: stacks up to 1,000 units still roll each unit; larger stacks draw the count from the normal approximation to the same binomial (4% rot, 20% decay) in constant time.
- Denormalized `tile.people` arrays in MongoDB could drift from `characters.(x,y,z)`. Fixed: derive tile occupants directly from indexed `characters(x, y, z)`.
- `apps/website/routes/register.coffee` had optional Google reCAPTCHA. Dropped per decision 3; replaced with IP rate limiting.
- `apps/website/routes/register.coffee` did not check `settlement.open` server-side when a `settlement` ID was POSTed. Fixed: `game.Register` rejects closed and destroyed settlements.
- `apps/website/views/_page.pug` and `home.pug` embedded a legacy third-party `tag.getdrip.com` tracking script. Omitted in the Go templates.
- `apps/game/routes/dev.coffee` trusted `req.session.developer`, copied at login, so revoking developer status (or resetting a password) did not affect browsers already logged in. Fixed (issue #1): `game.AdminSetDeveloper` applies the flag to the player's live sessions and, on revocation, ends any possession; `game.AdminChangePassword` deletes all of the player's sessions; a password change on `/profile/{slug}` deletes every other session but keeps the one making the change.
- `POST /game/dev/remove-player/{slug}` on the character a developer was possessing deleted the developer's session through the `sessions.character_id` cascade, logging them out (issue #4). Fixed: `store.RemovePlayer` first returns sessions possessing the removed character to their developer, and deletes sessions in which the removed character was possessing someone (which `ON DELETE SET NULL` would otherwise leave logged in as the possessed player).
- `apps/game/routes/dev.coffee` `teleport-to-coords` accepted any `z`, placing the developer on a tile that does not exist in the world (e.g. `z=7`, or `z=1` with no building). Fixed (issue #5): `game.DevTeleportToCoords` accepts only `z` 0 and 1, and `z` 1 only where the exterior tile has a building with an interior; the handler shows the refusal on `/game/dev` instead of returning 500.
- `apps/game/routes/actions.coffee` and `move.coffee` track `last_action` / `last_move` rate limits in an unbounded process-local JS object keyed by character name. Fixed: clean, testable cooldown check with injected clock.
- The Go port initially recorded the action cooldown (and the 60 s `attack_building` cooldown) before checking the request, so refused actions used them up (issue #3). Fixed to match `apps/game/routes/actions.coffee` and `data/actions/attack_building.coffee`: `game.ActionParams.Admit` records the cooldowns only after the availability, daze, and AP checks pass. `move.coffee` recorded `last_move` before validating the direction; the Go handler now refuses an unknown direction name (e.g. `/game/move/north`) before the move cooldown, while other refused moves (blocked terrain, wrong level, AP) still use it as in the original.
- `data/buildings/shrine_fertility.coffee` repair recipe referenced `water_pot` and `stone_sickle` instead of `pot_water` and `sickle_stone`. Fixed in `internal/data/buildings.go` so recipe validation passes.
- `data/map-backups/bootstrap.tsv` is an outdated map referencing pre-migration terrain `grassland` and archived region `midlands` (`data/regions-old/`), whereas `data/map-backups/shintolin.tsv` (4,466 tiles) matches all current terrains and regions. `internal/data` embeds `shintolin.tsv` and `bootstrap` defaults to it.
- `data/terrains/grassland_1.coffee` declared `dig_odds: (tile, character)` with reversed parameter order so diminishing returns read `character.searches` instead of `tile.searches`. Fixed: `dig_odds` uses the tile's `searches` like `forest_1` and `floodplain`.
- `apps/game/views/game/chat/` had minor template bugs: `kicked_from_settlement.pug` omitted the `msg` argument to `+timestamp()`, `attack_nearby.pug` and `attacked.pug` used literal backticks inside `<a href=...>`, `damage_building_nearby.pug` misspelled `span.target` as `span.taret`, and `announce.pug` interpolated raw `!{msg.text}`. Fixed in `internal/web/templates/chat_messages.html` (announcements render via `goldmark` with raw HTML disabled).
- `apps/game/views/_layout.pug` embedded the legacy `tag.getdrip.com` tracking script and used a `GET /logout` link. Omitted Drip and replaced logout with a `POST /logout` form in `layout_game.html`.
- `data/actions/kick_out.coffee` tagged `kick_out` as `category: 'target'` even though `actions-building.pug` renders it on the Building tab. Counted under Building in `internal/game/actions.go` so empty-tab messages stay accurate.
- `data/actions/attack_player.coffee`, `use_self.coffee`, `use_player.coffee`, `kick_out.coffee`, `settlement_kick.coffee`, and `apps/game/routes/settle.coffee` lacked server-side checks for item ownership, same-tile proximity, or skill prerequisites on forged POSTs. Fixed in `internal/game` so every action validates ownership, tile presence, and prerequisites before mutating state.
- `queries/tiles_in_circle_around.coffee` computed `y3 = y2 - y2` (always 0) and `queries/distance_to_closest_totem.coffee` added coordinates (`center.x + t.x`) and reversed the distance sort. Fixed in `internal/game/cmd_settlements.go` using true Euclidean distance sorted ascending.
- `commands/attack.coffee` incremented `deaths` in both `update_character_hp` and `update_target` on PvP kills, and `commands/destroy_building.coffee` passed `sender = null` to `send_message_coords`/`send_message_settlement` (silently dropping notifications). Fixed in `internal/game/cmd_combat.go`.
- `data/actions/kick_out.coffee` sent event type `kicked_out` (the provisional settlement removal template) instead of `kicked` ("@Sender kicked you out of the Building"). Fixed in `internal/game/actions_exec.go`.
- `commands/update_profile.coffee` unconditionally overwrote `bio`, `image_url`, and `title` with empty values when the separate Change Email or Change Password forms posted only `email` or `password`. Fixed in `internal/game/profiles.go` and `internal/web/website_profile.go` so omitted form fields preserve existing values.
- `commands/leave_settlement.coffee` wrote `settlement.leader?._id.toString is character._id.toString()` (missing `()` on `toString`), so `left_nearby` never marked a departing leader. Fixed in `internal/game/settlement_profile.go`.
- `apps/website/views/settlement-view.pug` linked destroyed settlements' destroyers to `/profiles/<slug>` instead of `/profile/<slug>`, and `apps/game/routes/dev.coffee` redirected `remove-player` to `/rankings?metric=younguns` instead of `/rankings/younguns`. Fixed in `internal/web/templates/settlement.html` and `internal/web/game_dev.go`.

Preserve and document (game rules & balance — audit further in Phases 2–6):
- `apps/game/routes/game.coffee` uses `MAX_WEIGHT = 50` for the HUD encumbrance tier/bar while `queries/cost_to_enter.coffee` uses `MAX_WEIGHT = 70` for doubling movement AP. Preserved as `game.MaxDisplayWeight` (50) and `game.MaxMoveWeight` (70).
- `queries/calculate_hunger_debuff.coffee` always returns `0`. Preserved in `game.CalculateHungerDebuff`.
- `data/actions/field_sow.coffee` checks `ic.count > COUNT` (`> 10`, requiring 11+ wheat to sow 10). Preserved in `game.ComputeAvailableActions`.
- `data/buildings/guardstand.coffee` references `MAX_OCCUPANCY` without defining it (`length <= undefined` is always false, giving 0 recovery); `guardstand_pre` is also `developer: true`. Documented via `RecoverySpec.BrokenZeroOccupancy` in `internal/data/buildings.go`.
- `bin/dev/bootstrap-production` created a developer account with a well-known name and password. Fixed: `sjantolin bootstrap` has no default account; it requires `$SJANTOLIN_BOOTSTRAP_ACCOUNT`, `$SJANTOLIN_BOOTSTRAP_EMAIL`, and a 12-64 character `$SJANTOLIN_BOOTSTRAP_SECRET`, takes none of them as flags, and hashes the password at `bcrypt.DefaultCost`. Only the `play` driver, which builds throwaway test worlds, still defaults to `Ecce` / `password`.
- `apps/game/views/game/chat-entry.pug` and `actions-building.pug` limited chat (255) and building writing (32) only with `maxlength` in the browser, bios and settlement descriptions had no limit, and `apps/game/routes/chat.coffee` had no throttle, so one player could store megabytes per request, and an `/ooc` line is stored once per active player. Fixed: `game.MaxChatLength` (255), `MaxWritingLength` (32), `MaxBioLength` (2,000), and `MaxSettlementDescriptionLength` (4,000) characters are enforced on the server, chat has a 2-second per-character cooldown, and request bodies are capped at 1 MiB.
- `data/items/huckleberry.coffee` returns literal `0.5` in Winter instead of `odds * 0.5`. Preserved via `Item.WinterSearchLiteral`.
- `data/terrains/lake_shore.coffee` returns `{stone: 0.25}` directly without `define_loot_table` (no search diminishing returns). Preserved via `Terrain.SearchNoDiminishing`.
- `bin/tick_hunger/_tick` is a no-op; hunger runs once daily inside `bin/tick_day/_tick` (`bin/tick_day/hunger`).
- `bin/tick_day/hunger` auto-eats a food item from inventory whenever the character has any food (even if `hunger > 0`), only reduces `hunger` / `hp` / `hp_max` when carrying no food, and does not send the `hungry` event message (which only existed in the uninvoked scratch script `hungertest`). Preserved in `game.TickHunger`.
- `time.js` computes the game year from `2009-03-16 UTC` with 12 real-life days per year (3 days per season, 1 day per Early/Mid/Late month). Keep the exact arithmetic.
- `config.coffee` sets `ap_per_hour = 3.0`, `maximum_level = 18` (17 skills), `default_terrain = 'sea_deep'`, and starting item `1x ocarina` (unlike Ruby Shintolin's 9 noobcakes).
- `bin/tick_ap/recover_ap` runs every 10 minutes, adding `(recovery / 60.0) * 10.0` AP up to 100.

## 8. Checking correctness

- **Traceability:** Each ported Go function/method records its origin in a `Coffee:` doc comment line (e.g., `// Coffee: commands/move.coffee`). Before cutover, a Go tool under `tools/traceability` checks all files in `commands/`, `queries/`, `data/actions/`, `apps/*/routes/`, and `bin/tick_*` against those comments and an explicit `waived.txt`.
- **Static data validation:** `internal/data` tests verify every item/building/repair recipe ingredient, tool, skill tree entry, terrain reference, and region spawn entry (porting and expanding `test/recipes.coffee`).
- **Pure unit tests:** Port `test/coords_in_circle_around.coffee` and add table-driven tests for calendar/clock, loot tables, costs, recovery, weight, and combat math.
- **Store & handler tests:** Every store method tested against temporary/in-memory SQLite; every HTTP route tested via `httptest` including auth, developer guards, and `CrossOriginProtection`.
- **Scripted playthrough:** `sjantolin play` runs `scripts/playthrough.jsonl` as part of `go test ./...` before cutover.

## 9. Housekeeping

- License is AGPL-3.0-or-later (`LICENSE`). All new Go files carry the copyright and `SPDX-License-Identifier: AGPL-3.0-or-later` header.
- `.gitignore` excludes `tmp/`, `*.db`, `*.db-*`, `.env.local`, `.env.*.local`, and `/sjantolin`, while allowing `internal/store/schema.sql` and `.env.{agent,development,production}` to be committed.
