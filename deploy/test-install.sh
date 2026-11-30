#!/usr/bin/env bash
# Tests deploy/install.sh in a local container that stands in for the
# production droplet (deploy/container/Containerfile: Ubuntu 24.04 booted with
# systemd, a fake old Shintolin holding 127.0.0.1:8080, and a stub Caddy).
# Needs Apple's `container` CLI. Talks to no server.
#
#   deploy/test-install.sh
#
# Scenarios, each checked from inside the container:
#   1. first deploy without the bootstrap account: refused, nothing changed
#   2. first deploy: world built, account created, Shintolin replaced
#   3. second deploy: nothing rebuilt, Caddyfile not re-saved
#   4. a build that does not start: Shintolin restored
# Prints one PASS or FAIL line per check, and exits 1 if any failed.
set -euo pipefail

IMAGE=sjantolin-deploy-test
NAME=sjantolin-deploy-test
STAGE=tmp/deploy-test/stage

cd "$(git rev-parse --show-toplevel)"

case "$(uname -m)" in
arm64 | aarch64) goarch=arm64 ;;
x86_64) goarch=amd64 ;;
*) echo "test-install: unsupported host $(uname -m)" >&2; exit 1 ;;
esac

rm -rf tmp/deploy-test
echo "== stage linux/$goarch"
deploy/stage.sh "$goarch" "$STAGE"

echo "== build $IMAGE"
mkdir -p tmp/deploy-test
# Not -q: with it, `container build` 1.3 can hang without output.
container build -t "$IMAGE" -f deploy/container/Containerfile deploy/container \
	>tmp/deploy-test/image.log 2>&1 </dev/null || { tail -20 tmp/deploy-test/image.log >&2; exit 1; }

container rm -f "$NAME" >/dev/null 2>&1 || true
trap 'container rm -f "$NAME" >/dev/null 2>&1 || true' EXIT

# systemd needs full capabilities and a writable /run to boot as PID 1.
container run -d --name "$NAME" --cap-add ALL --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
	--volume "$PWD/$STAGE:/stage:ro" "$IMAGE" /sbin/init >/dev/null

inside() { container exec "$NAME" bash -c "$1"; }

for _ in $(seq 1 30); do
	state=$(inside 'systemctl is-system-running' 2>/dev/null || true)
	[[ $state == running || $state == degraded ]] && break
	sleep 1
done
echo "== container systemd: $state"

failures=0
check() { # check <description> <shell test run in the container>
	if inside "$2" >/dev/null 2>&1; then
		echo "PASS  $1"
	else
		echo "FAIL  $1"
		failures=$((failures + 1))
	fi
}
deploy() { # deploy: run install.sh from a fresh copy of the stage, as deploy.sh does
	inside 'rm -rf /root/sjantolin-deploy && cp -r /stage /root/sjantolin-deploy &&
		bash /root/sjantolin-deploy/install.sh && rm -rf /root/sjantolin-deploy'
}
sql() { echo "sqlite3 /var/lib/sjantolin/sjantolin.db \"$1\""; }

echo "== 1. first deploy without the bootstrap account"
if deploy >tmp/deploy-test/1.log 2>&1; then
	echo "FAIL  install.sh succeeded without SJANTOLIN_BOOTSTRAP_*"
	failures=$((failures + 1))
else
	echo "PASS  install.sh refused to run"
fi
grep -q 'needs SJANTOLIN_BOOTSTRAP_ACCOUNT' tmp/deploy-test/1.log &&
	echo "PASS  it named the missing variable" || { echo "FAIL  it named the missing variable"; failures=$((failures + 1)); }
check "shintolin still running" "systemctl is-active --quiet shintolin"
check "nothing installed" "[[ ! -e /opt/sjantolin/sjantolin && ! -e /etc/systemd/system/sjantolin.service ]]"

echo "== 2. first deploy"
inside 'install -d -m 0750 /opt/sjantolin && printf "%s\n" \
	SJANTOLIN_BOOTSTRAP_ACCOUNT=Founder \
	SJANTOLIN_BOOTSTRAP_EMAIL=founder@example.com \
	SJANTOLIN_BOOTSTRAP_SECRET=container-test-secret \
	>/opt/sjantolin/.env.production.local && chmod 0600 /opt/sjantolin/.env.production.local'
if deploy >tmp/deploy-test/2.log 2>&1; then
	echo "PASS  install.sh succeeded"
else
	echo "FAIL  install.sh failed; see tmp/deploy-test/2.log"
	failures=$((failures + 1))
fi
check "sjantolin active and enabled" "systemctl is-active --quiet sjantolin && systemctl is-enabled --quiet sjantolin"
check "backup timer active and enabled" "systemctl is-active --quiet sjantolin-backup.timer && systemctl is-enabled --quiet sjantolin-backup.timer"
check "shintolin stopped and disabled" "! systemctl is-active --quiet shintolin && ! systemctl is-enabled --quiet shintolin"
check "shintolin backup timer stopped and disabled" "! systemctl is-active --quiet shintolin-backup.timer && ! systemctl is-enabled --quiet shintolin-backup.timer"
check "the game answers /healthz on 127.0.0.1:8080" "[[ \$(curl -fsS http://127.0.0.1:8080/healthz) == ok ]]"
check "the home page loads" "curl -fsS -o /dev/null http://127.0.0.1:8080/"
check "the world has 6,180 tiles" "[[ \$($(sql 'select count(*) from tiles')) == 6180 ]]"
check "Founder is the only account, and a developer" "[[ \$($(sql "select group_concat(name || ':' || developer) from characters")) == Founder:1 ]]"
check "no Ecce account" "[[ \$($(sql "select count(*) from characters where name = 'Ecce'")) == 0 ]]"
check "the database belongs to sjantolin, unreadable by others" "[[ \$(stat -c '%U %a' /var/lib/sjantolin/sjantolin.db) == 'sjantolin 640' ]]"
check ".env.production.local is root:sjantolin 0640" "[[ \$(stat -c '%U:%G %a' /opt/sjantolin/.env.production.local) == 'root:sjantolin 640' ]]"
check "no half-built database left" "[[ ! -e /var/lib/sjantolin/sjantolin.db.new ]]"
check "the paint-only map script is installed, the Ecce one is not" "[[ -e /opt/sjantolin/scripts/map-expansion.jsonl && ! -e /opt/sjantolin/scripts/dev-map.jsonl ]]"
check "the new Caddyfile is installed" "cmp -s /stage/Caddyfile /etc/caddy/Caddyfile"
check "the old Caddyfile is kept" "grep -l 'reverse_proxy 127.0.0.1:8080' /etc/caddy/Caddyfile.2* | xargs grep -q '^shintolin.pbbgaming.com {'"
check "Caddy was reloaded once" "[[ \$(wc -l </run/caddy-reloads) == 1 ]]"
check "the stage was removed" "[[ ! -e /root/sjantolin-deploy ]]"
check "a backup runs and holds the world" "systemctl start sjantolin-backup.service &&
	b=\$(ls /var/lib/sjantolin/backups/sjantolin-*.db) && [[ \$(sqlite3 \"\$b\" 'select count(*) from tiles') == 6180 ]]"
check "the game logged no trust-proxy warning" "! journalctl -u sjantolin --no-pager | grep -q 'warning: trusting'"

echo "== 3. second deploy"
if deploy >tmp/deploy-test/3.log 2>&1; then
	echo "PASS  install.sh succeeded again"
else
	echo "FAIL  second install.sh failed; see tmp/deploy-test/3.log"
	failures=$((failures + 1))
fi
grep -q 'building the world' tmp/deploy-test/3.log &&
	{ echo "FAIL  the world was rebuilt"; failures=$((failures + 1)); } || echo "PASS  the world was not rebuilt"
check "still one account" "[[ \$($(sql 'select count(*) from characters')) == 1 ]]"
check "the Caddyfile was not saved or reloaded again" "[[ \$(ls /etc/caddy/Caddyfile.2* | wc -l) == 1 && \$(wc -l </run/caddy-reloads) == 1 ]]"
check "sjantolin answers" "curl -fsS -o /dev/null http://127.0.0.1:8080/healthz"

echo "== 4. a build that does not start, on a server still running shintolin"
inside 'systemctl disable --now --quiet sjantolin sjantolin-backup.timer &&
	systemctl enable --now --quiet shintolin shintolin-backup.timer'
inside 'rm -rf /root/sjantolin-deploy && cp -r /stage /root/sjantolin-deploy &&
	printf "#!/bin/sh\necho broken build >&2\nexit 1\n" >/root/sjantolin-deploy/sjantolin'
if inside 'bash /root/sjantolin-deploy/install.sh' >tmp/deploy-test/4.log 2>&1; then
	echo "FAIL  install.sh succeeded with a broken build"
	failures=$((failures + 1))
else
	echo "PASS  install.sh failed"
fi
check "shintolin running and enabled again" "systemctl is-active --quiet shintolin && systemctl is-enabled --quiet shintolin"
check "shintolin backup timer enabled again" "systemctl is-enabled --quiet shintolin-backup.timer"
check "sjantolin stopped and disabled" "! systemctl is-active --quiet sjantolin && ! systemctl is-enabled --quiet sjantolin"
check "Caddy untouched" "[[ \$(wc -l </run/caddy-reloads) == 1 ]]"

echo "== $failures failed"
[[ $failures == 0 ]]
