# sjantolin

The single binary of the game: the web server, the tick scheduler, and the CLI commands.

```sh
sjantolin -env <environment> [command] [flags]
```

| Command | What it does |
|---|---|
| `serve` | Runs the web server and the periodic tick scheduler. The default when no command is given. |
| `initdb` | Creates the database tables. Safe to repeat. |
| `bootstrap` | Loads the world map (`shintolin.tsv`) and creates the initial developer account named by `$SJANTOLIN_BOOTSTRAP_ACCOUNT`, `$SJANTOLIN_BOOTSTRAP_EMAIL`, and `$SJANTOLIN_BOOTSTRAP_SECRET` (all required; never flags). |
| `tick` | Runs one tick group now: `ap`, `hourly`, or `day`. |
| `admin` | Manages accounts (`set-dev`, `unset-dev`, `change-password`, `grant-badge`, `grant-ap`, `ban`, `unban`). |
| `play` | Runs a script of game commands without the web server, printing one JSON object per command. |
| `backup` | Writes a consistent copy of the database to a new file with SQLite `VACUUM INTO`; safe while the server runs. Used daily by `deploy/backup.sh` (see `DEPLOY.md`). |
| `version` | Prints the version. |

`sjantolin -h` lists the commands, and `sjantolin -env <environment> <command> -h` lists a command's flags.

## Playing from the command line (`sjantolin play`)

`play` drives the game directly through `internal/game` and renders player-facing outcomes using `internal/web`'s exact chat/event templates.

```sh
sjantolin -env agent play -db :memory: -seed 7 -now 2013-01-06T12:00:00Z scripts/dev-map.jsonl scripts/playthrough.jsonl
```

Flags:

- `-db`: SQLite database path or `:memory:` (defaults from `$SJANTOLIN_DATABASE`, or `sjantolin.db`).
- `-seed`: deterministic PRNG seed (`0` uses an unpredictable random source).
- `-now`: initial UTC clock timestamp in RFC3339 format (empty uses the real clock).
- `-keep-going`: continue executing remaining commands after a command fails.
- `-no-cheats`: reject any `dev` cheat commands (useful to prove an organic playthrough uses no cheats).

A script is one JSON object per line. Blank lines and lines starting with `#` or `//` are skipped. With no script files named (or `-`), commands are read from standard input. Unknown JSON fields are rejected on every command.

### Commands

| `do` | Members | What it does |
|---|---|---|
| `bootstrap` | optional `map`, `tiles`, `admin`, `email`, `password`, `x`, `y` | Initializes schema, loads a map (default `shintolin.tsv`) or inline tiles, and ensures the admin account exists (default `Ecce` / `ecce@example.com` / `password`, for throwaway test worlds only). |
| `signup` | `name`; optional `email`, `password`, `settlement` | Registers a player. Without `password`, the player cannot log in through the web. |
| `login` | `email`, `password` | Verifies player credentials via `game.Authorize`. |
| `act` | `as`, `action`; optional `item`, `recipe`, `building`, `count`/`number`/`quantity`, `dir`/`x`/`y`/`z`, `text`/`message`, `option`, `target`, `times`, `until`, `expect` | Executes `move`, `say`, `settle`, or any of the 25 game actions. Supports `times` / `until` loops and `expect` substring checks. |
| `look` | `as`; optional `expect` | Read-only snapshot of player state and scene (season, date, region, terrain, building, description, available actions, players, creatures, ground items, rendered messages). |
| `walk` | `as`, `x`, `y` | Walks tile-by-tile along the least-AP Dijkstra route (routing around cliffs and deep water), paying real AP. |
| `forage` | `as`, `until_has` (item -> count); optional `drop`, `times` | Searches until all requested items are carried, moving to nearby fresh tiles when a tile diminishes and dropping unwanted/surplus items. |
| `hunt` | `as`, `creature` (or `animal`); optional `item` (weapon; default `fist`), `times` | Routes to the nearest creature of that kind and attacks it until killed, chasing it when it flees. |
| `chat` | `as`, `text`; optional `expect` | Sends chat via `/say`, `/shout`, `/w`, `/me`, `/ooc`, or `/g`. |
| `settle` | `as`, `name`; optional `expect` | Founds a settlement on the player's current tile. |
| `skill` | `as`, and `buy` or `sell`; optional `expect` | Learns or unlearns a skill. |
| `vote` | `as`, `candidate`; optional `settlement`, `expect` | Votes for a settlement member for leader. |
| `settlement` | `as`, `name`, and `set`+`value` or multi-field edits (`motto`, `description`, `open`, `new_name`, `leader_title`, `member_title`, `provisional_title`, `image_url`, `website_url`) | Edits settlement settings as its leader. |
| `promote` | `as`, `target`; optional `settlement`, `expect` | Promotes a provisional settlement member to full member. |
| `evict` | `as`, `target`; optional `settlement`, `expect` | Evicts a provisional member from a settlement. |
| `leave_settlement` | `as`; optional `settlement`, `expect` | Leaves the player's current settlement. |
| `profile` | `as`; optional `bio`, `image_url`, `title` | Updates player profile fields. |
| `tick` | `group` (`ap`, `hourly`, `day`); optional `times` | Runs one or more periodic tick groups. |
| `admin` | `task` (`grant-ap`, `set-dev`, `unset-dev`, `ban`, `unban`, `grant-badge`, `change-password`), `players` (or `player`), optional `badge`, `password` | Runs an administrative account task. |
| `dev` | `task` (`teleport`, `give_item`, `give_xp`, `replenish_ap`, `replenish_hp`, `daze`, `spawn_creature`, `construct`, `destroy_building`, `announce`, `remove_player`) | Runs a developer cheat (rejected when `-no-cheats` is set). |
| `paint` | `terrain`, `x`, `y`; optional `region`, `z`, `w`, `h` | Paints a tile or rectangle of up to 10,000 tiles. |
| `wait` | `for` (duration e.g. `"24h"`) or `until` (season: `Spring`, `Summer`, `Autumn`, `Winter`) | Advances the script clock without running ticks. |
| `clock` | `now` (RFC3339) | Sets the script clock directly. |
| `seed` | `seed` (uint64) | Reseeds the PRNG. |
| `assert_player` | `as`, plus any of `x`, `y`, `z`, `hp`, `hp_min`, `hp_max`, `ap_min`, `ap_max`, `level`, `xp_min`, `kills_min`, `frags_min`, `deaths_min`, `revives_min`, `has_skill`, `lacks_skill`, `has_item`, `item_count`, `item_min`, `has_badge`, `banned`, `developer`, `settlement` | Asserts player state directly against SQLite. |
| `assert_tile` | `x`, `y`, plus any of `z`, `terrain`, `region`, `building`, `hp_min`, `hp_max`, `writing`, `settlement`, `has_item`, `item_count`, `item_min` | Asserts tile state. |
| `assert_settlement` | `settlement`, plus any of `leader`, `open`, `destroyed`, `members_min`, `favor_min` | Asserts settlement state. |
| `assert_message` | `as`, optional `type`, `contains` | Asserts a matching message exists in the player's history (matching raw text, payload JSON, or rendered plain text). |
| `assert_view` | `as`, optional `has_action`, `lacks_action` | Asserts action availability in `LoadGameView`. |
| `assert_ranking` | `metric`, optional `top`, `min_rows`, `dev_view` | Asserts leaderboard contents. |

Every command also accepts optional `comment` and `expect_error` (case-insensitive substring that must match an error or game refusal).

### Output format

Each command prints one deterministic JSON object per line:

```json
{"line":10,"do":"act","ok":true,"outcome":"You head Northeast.","now":"2013-01-06T12:00:00Z","player":{"id":1,"name":"Alice","slug":"alice","x":6,"y":-1,"z":0,"hp":50,"max_hp":50,"ap":98,"hunger":12,"level":1,"xp":{"crafter":0,"herbalist":0,"wanderer":0,"warrior":0},"weight":1,"frags":1,"inventory":{"ocarina":1},"skills":[]}}
```

- Game rule refusals (such as insufficient AP or XP) roll back any partial writes, return `ok: true` with the refusal in `outcome`, and can be asserted with `expect` or `expect_error`.
- Command errors and failed assertions return `ok: false` with `error` explaining why, roll back the transaction, and cause `play` to exit with status 1 (stopping immediately unless `-keep-going` is passed).
- A repeated `act` (`times` or `until`) runs each iteration in its own savepoint. A refusal ends the loop and undoes only its own partial writes; the iterations before it are kept, `times` counts them, and the refusal is the `outcome`. An `until` that is never matched still fails the command, but the actions that ran are kept.

## Scripts

- `scripts/dev-map.jsonl`: builds the expanded **6,180-tile** development/testing world map (bootstraps the 4,466-tile embedded `shintolin.tsv` plus 1,714 contiguous expansion tiles across The Westwood, Latis Plains, and The Feral Hills).
- `scripts/playthrough.jsonl`: cheat-free organic playthrough (`-no-cheats`) tested across all four seasons and multiple seeds.
- `scripts/playthrough-features.jsonl`: dev-cheat feature-coverage script testing high-tier and seasonal mechanics (farming, shrines, stockpiles, quarrying, digging, filling, `kick_out`, self-revive rules, announcements, and dev tools).
