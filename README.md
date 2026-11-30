# Sjantolin

A persistent multiplayer browser game set in the Stone Age, implemented as a single Go binary backed by SQLite.

Sjantolin is a Go/SQLite port of [JohnJuraz/shintolin-1](https://github.com/JohnJuraz/shintolin-1) (a Node.js/CoffeeScript port of [Troy Goode's](https://github.com/troygoode/shintolin) version of [Isaac Lewis' Ruby Shintolin](https://github.com/IsaacLewis/Shintolin)). The original CoffeeScript/Node/MongoDB source is preserved at the `coffeescript-original` git tag.

## Features

- **Single binary:** Web application, static assets, compiled CSS, HTML templates, world map (`shintolin.tsv`, 4,466 tiles), release notes, and embedded SQLite schema are bundled into one executable.
- **Built-in scheduler:** Runs periodic `ap` (every 10 minutes), `hourly`, and `day` UTC game ticks inside the server process with at-most-once downtime catch-up.
- **No external runtime dependencies:** Uses pure-Go SQLite (`zombiezen.com/go/sqlite`), Go `net/http` + `html/template`, `http.CrossOriginProtection`, per-IP auth rate limiting, and `goldmark` Markdown rendering.
- **Scripted playthrough runner:** Deterministic JSONL scenario runner (`sjantolin play`, documented in [PLAYTHROUGH.md](PLAYTHROUGH.md)).

## Quick Start

Requires Go 1.27+.

```sh
# 1. Initialize the SQLite database and load the world map + your developer account
#    (set SJANTOLIN_BOOTSTRAP_* in .env.development.local first; see below)
mkdir -p tmp
go run ./cmd/sjantolin -env development bootstrap -db tmp/sjantolin.db

# 2. Start the server (HTTP + built-in tick scheduler)
go run ./cmd/sjantolin -env development serve -db tmp/sjantolin.db -addr localhost:8080
```

Browse to `http://localhost:8080/`.

### Initial Developer Account

`bootstrap` creates the first developer account from three environment variables, which it requires and never takes as flags (keep them in `.env.<env>.local`, which Git ignores):

```sh
SJANTOLIN_BOOTSTRAP_ACCOUNT=<character name: 4-20 letters, digits, underscores>
SJANTOLIN_BOOTSTRAP_EMAIL=<login email>
SJANTOLIN_BOOTSTRAP_SECRET=<password: 12-64 characters>
```

There is no default account. If the account already exists, `bootstrap` leaves it unchanged.

## CLI Subcommands

All operational subcommands accept `-env <development|test|production|agent>` (or `$PBEM_ENV`):

```sh
sjantolin version
sjantolin -env <env> serve [-addr host:port] [-db path] [-trust-proxy]
sjantolin -env <env> initdb [-db path]
sjantolin -env <env> bootstrap [-db path] [-map name-or-file]   # account from $SJANTOLIN_BOOTSTRAP_*
sjantolin -env <env> tick [-db path] <ap|hourly|day>
sjantolin -env <env> admin [-db path] <set-dev|unset-dev|change-password|grant-badge|grant-ap|ban|unban> ...
sjantolin -env <env> play [-db path] [-seed n] [-now RFC3339] [-keep-going] [-no-cheats] [script ...]
sjantolin -env <env> backup [-db path] <file>   # consistent copy, safe while the server runs
```

## Configuration

Settings are loaded from environment files in precedence order (`.env.<env>.local`, `.env.local`, `.env.<env>`, `.env`), with real process environment variables taking highest precedence:

| Variable | Description | Default |
|---|---|---|
| `SJANTOLIN_HOST` | Listen host | `localhost` |
| `SJANTOLIN_PORT` | Listen port | `8080` |
| `SJANTOLIN_DATABASE` | SQLite database path (or `:memory:`) | `sjantolin.db` |
| `SJANTOLIN_TRUST_PROXY` | Trust `X-Forwarded-For` and `X-Forwarded-Proto`; only behind a proxy, listening on loopback | `false` |
| `SJANTOLIN_BOOTSTRAP_ACCOUNT` | `bootstrap`: developer character name | required |
| `SJANTOLIN_BOOTSTRAP_EMAIL` | `bootstrap`: developer login email | required |
| `SJANTOLIN_BOOTSTRAP_SECRET` | `bootstrap`: developer password (12-64 characters) | required |
| `SJANTOLIN_PUBLIC_URL` | Public base URL | — |
| `SJANTOLIN_FILES_DIR` | Scratch/data directory | — |
| `SJANTOLIN_FORCE_SEASON` | Pin game calendar to `SPRING`, `SUMMER`, `AUTUMN`, or `WINTER` | — |

## Testing & Verification

```sh
go vet ./...
go test ./...
go run ./cmd/sjantolin -env agent play -db :memory: -no-cheats scripts/dev-map.jsonl scripts/playthrough.jsonl
go run ./cmd/sjantolin -env agent play -db :memory: scripts/dev-map.jsonl scripts/playthrough-features.jsonl
```

## License

Shintolin / Sjantolin: a persistent multiplayer browser game, set in the stone age.
Copyright (C) 2013 Troy Goode; Go port Copyright (C) 2026 Michael D Henderson.

This program is free software: you can redistribute it and/or modify it under the terms of the GNU Affero General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License along with this program. If not, see <http://www.gnu.org/licenses/>.
