#!/usr/bin/env bash
# Builds Sjantolin for Linux on this machine and installs it on the server,
# where it replaces the old Shintolin game.
#
#   deploy/deploy.sh [host]        # host defaults to sjantolin.pbbgaming.com
#
# Run from the root of a clean checkout. It runs the checks, cross-compiles,
# copies the binary and the files under deploy/ to the server over ssh (as
# root), installs them, and restarts the game. It is safe to repeat.
#
# On the first deploy, when the server has no database yet, it builds the
# world: `sjantolin bootstrap` loads the map and creates the developer account
# named in /opt/sjantolin/.env.production.local on the server, then the paint
# commands from scripts/dev-map.jsonl extend the map. It never touches an
# existing database. See DEPLOY.md.
#
# It also stops and disables the old shintolin service and its backup timer,
# which held 127.0.0.1:8080. Their files and data are left in place. If the
# new game does not come up on a deploy that stopped the old one, the old one
# is started again.
set -euo pipefail

HOST=${1:-sjantolin.pbbgaming.com}
STAGE=tmp/deploy

cd "$(git rev-parse --show-toplevel)"

if [[ -n "$(git status --porcelain)" ]]; then
	echo "deploy: the working tree has uncommitted changes; commit them first" >&2
	exit 1
fi

echo "== checks"
go vet ./...
go test ./...

echo "== server architecture"
arch=$(ssh "root@$HOST" uname -m)
case "$arch" in
x86_64) goarch=amd64 ;;
aarch64 | arm64) goarch=arm64 ;;
*)
	echo "deploy: $HOST is $arch, which this script does not build for" >&2
	exit 1
	;;
esac
echo "$HOST is $arch"

echo "== build $(git rev-parse --short HEAD) for linux/$goarch"
deploy/stage.sh "$goarch" "$STAGE"

echo "== copy to $HOST"
ssh "root@$HOST" 'rm -rf /root/sjantolin-deploy'
scp -q -r "$STAGE" "root@$HOST:/root/sjantolin-deploy"

echo "== install on $HOST"
ssh "root@$HOST" 'bash /root/sjantolin-deploy/install.sh && rm -rf /root/sjantolin-deploy'

echo "== check https://$HOST"
# Caddy may take a few seconds to get a certificate for a new name.
for _ in $(seq 1 30); do
	if curl -fsS -o /dev/null "https://$HOST/healthz"; then
		echo "== deployed to https://$HOST"
		exit 0
	fi
	sleep 2
done
echo "deploy: the game runs on the server, but https://$HOST/healthz does not answer;" >&2
echo "        check 'journalctl -u caddy' on the server" >&2
exit 1
