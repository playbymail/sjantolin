#!/usr/bin/env bash
# Installs a staged Sjantolin build on this server. deploy/deploy.sh copies
# the stage (the binary, this script, and the files beside it) to the server
# and runs this script there as root; see DEPLOY.md. It can also be run by
# hand, or in a test container, from a copy of the stage.
set -euo pipefail
cd "$(dirname "$0")"

DB=/var/lib/sjantolin/sjantolin.db
LOCAL_ENV=/opt/sjantolin/.env.production.local

# Check everything that could stop the deploy before changing anything.
caddy validate --config Caddyfile --adapter caddyfile >/dev/null 2>&1 || {
	caddy validate --config Caddyfile --adapter caddyfile; exit 1; }

first_deploy=false
if [[ ! -e "$DB" ]]; then
	first_deploy=true
	for var in SJANTOLIN_BOOTSTRAP_ACCOUNT SJANTOLIN_BOOTSTRAP_EMAIL SJANTOLIN_BOOTSTRAP_SECRET; do
		if ! grep -q "^$var=." "$LOCAL_ENV" 2>/dev/null; then
			echo "deploy: first deploy needs $var in $LOCAL_ENV on the server; see DEPLOY.md" >&2
			exit 1
		fi
	done
fi

id sjantolin >/dev/null 2>&1 ||
	useradd --system --home-dir /var/lib/sjantolin --shell /usr/sbin/nologin sjantolin

install -d -o root -g sjantolin -m 0750 /opt/sjantolin /opt/sjantolin/scripts
install -d -o sjantolin -g sjantolin -m 0750 /var/lib/sjantolin
install -o root -g sjantolin -m 0750 sjantolin /opt/sjantolin/sjantolin.new
mv -f /opt/sjantolin/sjantolin.new /opt/sjantolin/sjantolin
install -o root -g sjantolin -m 0750 backup.sh /opt/sjantolin/backup.sh
install -o root -g sjantolin -m 0640 .env.production /opt/sjantolin/.env.production
install -o root -g sjantolin -m 0640 scripts/map-expansion.jsonl /opt/sjantolin/scripts/map-expansion.jsonl
rm -f /opt/sjantolin/scripts/dev-map.jsonl
install -o root -g root -m 0644 sjantolin.service sjantolin-backup.service sjantolin-backup.timer \
	/etc/systemd/system/
# Written by hand on the server; the game must be able to read it, nobody else.
if [[ -e "$LOCAL_ENV" ]]; then
	chown root:sjantolin "$LOCAL_ENV"
	chmod 0640 "$LOCAL_ENV"
fi

# The same umask as the service (UMask=0027), so files the game creates here,
# such as the database, are not readable by other users.
game() { (umask 027 && cd /opt/sjantolin && runuser -u sjantolin -- ./sjantolin -env production "$@"); }

if $first_deploy; then
	# Build the world beside the real path and move it into place only once
	# it is complete, so a failure here leaves no half-built database that
	# the next deploy would mistake for a real one.
	echo "no database: building the world"
	rm -f "$DB.new" "$DB.new-wal" "$DB.new-shm"
	game bootstrap -db "$DB.new"
	game play -db "$DB.new" scripts/map-expansion.jsonl >/dev/null
	if [[ -e "$DB.new-wal" ]]; then
		echo "deploy: $DB.new-wal is still there after building the world" >&2
		exit 1
	fi
	mv "$DB.new" "$DB"
	echo "The developer account is created. Remove SJANTOLIN_BOOTSTRAP_SECRET from $LOCAL_ENV now."
fi

systemctl daemon-reload

# Sjantolin replaces Shintolin, which listens on the same port. Its files
# and database stay in /opt/shintolin and /var/lib/shintolin.
old_was_active=false
systemctl is-active --quiet shintolin.service && old_was_active=true
for unit in shintolin.service shintolin-backup.timer; do
	if systemctl cat "$unit" >/dev/null 2>&1; then
		systemctl disable --now --quiet "$unit"
		echo "stopped and disabled $unit"
	fi
done

systemctl enable --quiet sjantolin sjantolin-backup.timer
systemctl restart sjantolin
systemctl restart sjantolin-backup.timer

healthy=false
for _ in $(seq 1 20); do
	if curl -fsS -o /dev/null http://127.0.0.1:8080/healthz; then
		healthy=true
		break
	fi
	sleep 0.5
done
if ! $healthy; then
	echo "the game did not answer on 127.0.0.1:8080" >&2
	journalctl -u sjantolin -n 20 --no-pager >&2
	if $old_was_active; then
		systemctl disable --now --quiet sjantolin sjantolin-backup.timer
		systemctl enable --now --quiet shintolin.service shintolin-backup.timer
		echo "started shintolin again; Caddy was not changed" >&2
	fi
	exit 1
fi

# Keep the Caddyfile this replaces, once, so the old site can be restored.
if ! cmp -s Caddyfile /etc/caddy/Caddyfile; then
	cp -p /etc/caddy/Caddyfile "/etc/caddy/Caddyfile.$(date -u +%Y%m%dT%H%M%SZ)"
	install -o root -g root -m 0644 Caddyfile /etc/caddy/Caddyfile
	systemctl reload caddy
	echo "installed the new Caddyfile and reloaded Caddy"
fi

echo "running $(/opt/sjantolin/sjantolin version)"
