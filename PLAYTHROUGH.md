# Scripted Playthrough (`sjantolin play`)

`sjantolin play` runs a deterministic, self-verifying playthrough script written as newline-delimited JSON (`.jsonl`) against an in-memory or file-backed SQLite database.

## Running

Run the repository's end-to-end playthrough script:

```sh
go run ./cmd/sjantolin -env agent play scripts/playthrough.jsonl
```

Useful flags:

```sh
go run ./cmd/sjantolin -env agent play -verbose scripts/playthrough.jsonl
go run ./cmd/sjantolin -env agent play -db tmp/play.db scripts/playthrough.jsonl
go run ./cmd/sjantolin -env agent play -seed 42 -now 2013-01-06T12:00:00Z scripts/playthrough.jsonl
```

- `-db` defaults to `:memory:` so scripts run cleanly without touching disk unless a path is supplied.
- `-seed` sets the initial PRNG seed (default `1`).
- `-now` sets the initial UTC wall-clock timestamp in RFC3339 format.
- `-verbose` prints each step as it completes.
- Passing `-` as the script path reads JSONL from standard input.

`scripts/playthrough.jsonl` is also executed automatically by `go test ./...` (both in `internal/game` and `cmd/sjantolin`).

## Script Format

Each non-empty line in a `.jsonl` script is either:

- A comment line starting with `#` or `//`, or
- A JSON object with an `"op"` field (and optional `"comment"` and `"expect_error"` fields).

If `"expect_error"` is set, the step must fail with an error containing that substring (case-insensitive), which counts as an assertion. Unknown JSON fields are rejected so typos fail fast.

### Operations

| Category | `op` | Key fields |
|---|---|---|
| Clock & RNG | `clock`, `advance`, `seed` | `now` (RFC3339), `duration` (e.g. `"24h"`, `"10m"`), `seed` |
| World setup | `bootstrap`, `paint` | `map` or `tiles`, `admin`, `email`, `password`, `x`, `y`, `z`, `terrain`, `region` |
| Accounts & admin | `register`, `login`, `admin` | `player`, `email`, `password`, `settlement`, `action` (`set-dev`, `unset-dev`, `ban`, `unban`, `grant-badge`, `change-password`), `badge` |
| Dev helpers | `teleport`, `give_item`, `give_xp`, `replenish_ap`, `replenish_hp`, `daze`, `spawn_creature`, `construct`, `destroy_building`, `announce` | `player`, `x`, `y`, `z`, `item`, `count`, `category`, `amount`, `creature`, `as`, `building`, `text` |
| Gameplay | `move`, `action`, `chat`, `settle`, `buy_skill`, `sell_skill` | `player`, `dir`, `action`, `item`, `recipe`, `building`, `target`, `count`/`quantity`, `message`, `text`, `name`, `skill` |
| Profiles & governance | `update_profile`, `update_settlement`, `vote`, `promote`, `evict`, `leave_settlement` | `player`, `target`, `settlement`, `bio`, `image_url`, `title`, `motto`, `description`, `open` |
| Ticks | `tick` | `group` (`ap`, `hourly`, `day`) |
| Assertions | `assert_player`, `assert_tile`, `assert_settlement`, `assert_message`, `assert_view`, `assert_ranking` | See `PlayStep` in [play.go](internal/game/play.go) |

## What `scripts/playthrough.jsonl` Covers

1. **World bootstrap & accounts:** Loads all 4,466 tiles of `shintolin.tsv`, creates admin `Ecce`, registers multiple players, verifies valid and invalid logins, exercises admin badge granting and ban/unban, and updates a player profile.
2. **Movement & skills:** Walks across exterior tiles, learns and unlearns skills across all four skill trees, and verifies level changes.
3. **Crafting & gathering:** Crafts tools (`axe_hand`, `axe_stone`), searches, digs with a spade, chops forest timber, quarries rock, and fills a water pot at a freshwater stream.
4. **Building, storage, & repair:** Builds a campfire and stockpile, inscribes text, stores and retrieves items, damages a building with a weapon, and repairs it back to full HP.
5. **Seasonal farming:** Plows a field in Spring, sows wheat, waters it, advances through daily growth ticks into Autumn, and harvests the crop.
6. **Settlements & shrines:** Builds huts, founds `Oakhold` with a totem pole, opens recruitment, joins/promotes/votes/evicts/leaves, enters a Hunter's Shrine, and sacrifices an ivory tusk for settlement favor.
7. **Chat & announcements:** Exercises `/say`, `/shout`, `/w`, `/me`, `/ooc`, `/g`, and developer announcements, verifying message delivery.
8. **Items, interiors, combat, healing, & revival:** Gives/drops items, enters/exits a hut, kicks a dazed occupant out, applies a poultice for immediate revival, heals with honeycomb, plays an ocarina, verifies inhospitable-settlement self-revive rejection and unincorporated self-revive, hunts wildlife, and completes a PvP knockout.
9. **Ticks & rankings:** Runs `ap`, `hourly`, and `day` ticks and checks `kills`, `favor`, `bigtowns`, and `active` leaderboards.
