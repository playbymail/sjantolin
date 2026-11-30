# Deploying

The game runs at <https://sjantolin.pbbgaming.com> on a DigitalOcean droplet running Ubuntu 24.04 on x86_64.
`ssh root@sjantolin.pbbgaming.com` logs in as root.
The same droplet used to run Shintolin (`../shintolin`) at <https://shintolin.pbbgaming.com>; Sjantolin replaced it; that name no longer has a DNS record, and Caddy no longer serves it.

## First deploy

The first deploy builds the world and creates the developer account, which needs a name, email and password that only the server should know.
Before running it, put them in `/opt/sjantolin/.env.production.local` on the server:

```sh
ssh root@sjantolin.pbbgaming.com
install -d -m 0750 /opt/sjantolin
cat >/opt/sjantolin/.env.production.local <<'EOF'
SJANTOLIN_BOOTSTRAP_ACCOUNT=<character name: 4-20 letters, digits, underscores>
SJANTOLIN_BOOTSTRAP_EMAIL=<the email you will log in with>
SJANTOLIN_BOOTSTRAP_SECRET=<password: 12-64 characters>
EOF
chmod 0600 /opt/sjantolin/.env.production.local
```

The deploy refuses to start if any of the three is missing, before it changes anything.
It gives the file to `root:sjantolin`, mode `0640`, once the `sjantolin` user exists.
After the first deploy, delete the `SJANTOLIN_BOOTSTRAP_SECRET` line: the account exists, and the password is stored hashed.

## Deploy

From the root of a clean checkout:

```sh
deploy/deploy.sh
```

It runs `go vet` and `go test`, asks the server for its architecture, cross-compiles the binary for Linux on this machine (the droplet has no Go toolchain, and the game needs no cgo), copies it and the files under `deploy/` to the server, installs them, restarts the game, and checks that it answers, first on the server and then at its public URL.
The work is split in three: `deploy/stage.sh` builds and gathers what the server needs, `deploy/install.sh` installs it and runs on the server as root, and `deploy/deploy.sh` runs the checks and ties the two together over ssh.
It refuses to run with uncommitted changes, so what is deployed is always a commit.
It is safe to repeat, and is the same command for the first deploy and every later one.

On the first deploy, when there is no database, it builds the world in `/var/lib/sjantolin/sjantolin.db.new` and moves it into place only when it is complete:
`sjantolin bootstrap` loads the embedded map and creates the developer account, then `play` runs the paint commands of `scripts/dev-map.jsonl` (without its `bootstrap` line, which would create the `Ecce` test account) to extend the map to 6,180 tiles.
It never touches a database that exists.

Every deploy stops and disables `shintolin.service` and `shintolin-backup.timer` if they are there, because Shintolin listens on the same port.
If the new game then fails to answer, the deploy starts Shintolin again, leaves Caddy as it was, and exits with an error.

## Testing the deploy without the server

```sh
deploy/test-install.sh
```

It runs `install.sh` in a local container that stands in for the droplet (`deploy/container/Containerfile`: Ubuntu 24.04 booted with systemd, a fake Shintolin on `127.0.0.1:8080` with its backup timer, and a stub Caddy that only records reloads, so nothing asks Let's Encrypt for certificates).
It checks a refused first deploy, a first deploy, a repeat deploy, and the rollback to Shintolin when the new game does not start, printing one `PASS` or `FAIL` line per check.
It needs Apple's `container` CLI and talks to no server. Run it after changing anything under `deploy/`.

## On the server

| What | Where |
|------|-------|
| The binary, `backup.sh`, `.env.production`, `.env.production.local`, and the map script | `/opt/sjantolin`, owned by root, readable by the `sjantolin` group |
| The database, and the daily backups | `/var/lib/sjantolin/sjantolin.db`, `/var/lib/sjantolin/backups/`, owned by `sjantolin` |
| The game | `sjantolin.service`, run as the `sjantolin` user; it also runs the ticks |
| The backups | `sjantolin-backup.timer`, daily at 04:35 UTC, keeping 14 days |
| Caddy | the Ubuntu package from Caddy's apt repository; `/etc/caddy/Caddyfile` is `deploy/Caddyfile` |
| The old game | `/opt/shintolin` and `/var/lib/shintolin`, untouched; its services are disabled |

The game listens on `127.0.0.1:8080` only, and Caddy serves it on ports 80 and 443 with certificates it gets and renews itself.
It must stay on loopback: `SJANTOLIN_TRUST_PROXY` makes the game believe the client address in `X-Forwarded-For`, which only Caddy may set.
The game prints a warning at startup if it trusts that header while listening anywhere else.

Caddy also sets the security headers (HSTS, `nosniff`, no framing by other sites) and refuses request bodies over 1 MB.
Each time the deploy changes `/etc/caddy/Caddyfile`, it keeps the previous one beside it as `Caddyfile.<UTC timestamp>`.

The settings are in `.env.production`; the server reads it from its working directory, `/opt/sjantolin`.
To change a setting, change it in the repository, commit, and deploy; a restart logs nobody out, as sessions are kept in the database.
To try a value out first, put it in `/opt/sjantolin/.env.production.local` and run `systemctl restart sjantolin`; that file wins over `.env.production`, and the deploy never changes its contents.

`deploy/backup.sh` copies the database with the game's `backup` command (SQLite `VACUUM INTO`), which is safe while the server runs.
Copying the database file with `cp` is not: it can catch the file and its write-ahead log out of step.
The backups are on the same droplet, so they do not survive losing it; DigitalOcean's droplet backups, or copying them off now and then, cover that:

```sh
mkdir -p tmp/backups
scp 'root@sjantolin.pbbgaming.com:/var/lib/sjantolin/backups/*' tmp/backups/
```

## Running a command on the server

Run the game's commands as the `sjantolin` user, from `/opt/sjantolin`, so they read `.env.production` and any file they create belongs to the service:

```sh
ssh root@sjantolin.pbbgaming.com
cd /opt/sjantolin
runuser -u sjantolin -- ./sjantolin -env production admin set-dev <character name>
runuser -u sjantolin -- ./sjantolin -env production admin ban <character name>
```

Running them as root could leave the database's `-wal` and `-shm` files owned by root, which stops the server writing.

Other things worth knowing:

```sh
systemctl status sjantolin            # is it running
journalctl -u sjantolin -f            # its log, including each tick
systemctl list-timers sjantolin-backup.timer
systemctl status caddy
```

## Restoring a backup

```sh
systemctl stop sjantolin
cd /var/lib/sjantolin
mv sjantolin.db sjantolin.db.broken && rm -f sjantolin.db-wal sjantolin.db-shm
install -o sjantolin -g sjantolin -m 0640 backups/<the backup>.db sjantolin.db
systemctl start sjantolin
```

The ticks that fell due while the game was down run once when it starts.

## Going back to Shintolin

```sh
systemctl disable --now sjantolin sjantolin-backup.timer
cp /etc/caddy/Caddyfile.<timestamp> /etc/caddy/Caddyfile   # the one the first deploy replaced
systemctl reload caddy
systemctl enable --now shintolin shintolin-backup.timer
```
