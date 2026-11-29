# Play-through (`sjantolin play`)

`sjantolin play` drives the game without a web server, calling `internal/game` directly, rendering player-facing outcomes through `internal/web`'s templates, and printing one deterministic JSON object per command.
See [cmd/sjantolin/README.md](cmd/sjantolin/README.md) for the full command reference.

## Running

Run the cheat-free organic play-through on the expanded **6,180-tile** world map:

```sh
go run ./cmd/sjantolin -env agent play -db :memory: -seed 1 -now 2013-01-06T12:00:00Z -no-cheats scripts/dev-map.jsonl scripts/playthrough.jsonl
```

Run the dev-cheat feature-coverage script covering high-tier and seasonal systems:

```sh
go run ./cmd/sjantolin -env agent play -db :memory: scripts/dev-map.jsonl scripts/playthrough-features.jsonl
```

Populate a persistent agent database with the expanded 6,180-tile world before running `serve`:

```sh
go run ./cmd/sjantolin -env agent play scripts/dev-map.jsonl
go run ./cmd/sjantolin -env agent serve
```

All three scripts are verified automatically by `go test ./...` (`TestDevMap`, `TestPlaythrough` across all four seasons + multiple seeds with `-no-cheats`, and `TestPlaythroughFeatures` in [cmd/sjantolin/play_test.go](cmd/sjantolin/play_test.go)).

## The Expanded Map (`scripts/dev-map.jsonl`)

`scripts/dev-map.jsonl` starts from the 4,466-tile embedded `shintolin.tsv` world (`x -74..5`, `y -38..68`) and paints 1,714 additional non-overlapping contiguous tiles (`x -86..18`, `y -38..68`, **6,180 tiles total**):

- **Western Westwood (+360 tiles):** lush woodland (`forest_3`, `forest_4`) and a sunny settlement clearing (`grassland_1`).
- **Eastern Latis Plains (+782 tiles):** open grasslands, dirt roads, a forest copse, and southern river floodplains.
- **Eastern Feral Hills (+572 tiles):** rolling foothills, pine grove, and a freshwater stream.

Daily ticks spawn wildlife across all five wild regions (`ferals`, `hermit_lake`, `latis_plains`, `northern_crags`, `westwood`).

## Organic Play-through (`scripts/playthrough.jsonl`, `-no-cheats`)

Aside from `admin grant-ap` standing in for resting between sessions, every step uses real game actions paid in AP (verified with `-no-cheats` across Spring, Summer, Autumn, and Winter and tested over 40 season/seed runs):

| # | Stage | Covered |
|---|---|---|
| 1 | Accounts & profiles | Sign up `Alice` and `Bram`, verify valid and invalid `login`, grant badge, update profile |
| 2 | Pathfinding & searching | Dijkstra `walk` across the world into Northern Crags `rockyflat`, `look`, `search` until finding loot |
| 3 | Foraging, crafting, & skills | `forage` flint & stone, craft 6 `axe_hand`, buy `construction`, verify insufficient-XP refusal for `hafting` |
| 4 | Westwood settlement prep | `walk` to expanded Westwood, `forage` timber, build 3 `hut`s, `enter`/`write`/`look`/`exit` with HTML escaping, buy `forest_walk` |
| 5 | Chopping, campfire, & hafting | `chop` tree for `log`, build & fuel `campfire`, craft 2 more `axe_hand`, buy `hafting`, craft 5 `axe_stone` |
| 6 | Founding a settlement | Buy `settling` from organic wanderer XP, verify refusal on occupied tile, build `totem` (`/game/settle`), found `Oakhold` |
| 7 | Multiplayer chat & trade | `walk` `Bram` across the map to `Oakhold`, test `/say`, `/w`, `/me`, `/ooc`, `/shout`, `/g`, `give_player`, `drop` |
| 8 | Governance & moderation | `settlement_join`, `promote`, `vote`, open recruitment, `signup` into open settlement, `leave_settlement`, `evict`, `ban`/`unban` |
| 9 | Periodic ticks | `ap`, `hourly`, and two `day` ticks verifying elections and wildlife spawning across the 6,180-tile world |
| 10 | Wildlife hunting | `walk` `Bram` around Hermit Lake into The Feral Hills and `hunt` a wild `deer` (chasing as it flees) for `pelt`, `meat_raw`, and warrior XP |
| 11 | Herbalism, PvP, & revival | `forage` `thyme` and `bark`, craft `poultice`, knock out `Alice` in PvP, revive with `poultice` + `revive_self` |
| 12 | Rankings | Verify `kills`, `revives`, `bigtowns`, and `active` rankings |

## Feature-Coverage Script (`scripts/playthrough-features.jsonl`, dev cheats)

Uses `{"do":"dev",...}` cheats to reach and verify the remaining high-tier and seasonal systems on the same 6,180-tile world:

- **Skills:** buying across all 4 trees and `sell`ing a leaf skill.
- **Resource gathering:** `quarry` at Northern Crags `cliff_bottom`, `dig` on expanded Latis Plains `floodplain`, `fill` water pot at expanded Feral Hills `river_stream`.
- **Stockpiles & building combat:** `build`, `write`, `give_building`, `take_building`, `attack_building`, and `repair`.
- **Seasonal farming:** `wait until Spring`, plow `field`, `field_sow`, `field_water`, daily growth ticks, `wait until Autumn`, `field_harvest`.
- **Shrines & favor:** build `shrine_hunter`, `enter`, `sacrifice` `ivory_tusk`, verify `favor` ranking.
- **Interiors, revival rules, & dev tools:** `kick_out` dazed occupant, `use_self` honeycomb & ocarina, foreign-settlement self-revive rejection vs. unincorporated self-revive, `dev spawn_creature` with alias, `dev announce`, `dev destroy_building`, and `dev remove_player`.
