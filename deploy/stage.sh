#!/usr/bin/env bash
# Builds Sjantolin for linux/<goarch> and stages it with the files the server
# needs, ready for deploy/install.sh. Used by deploy/deploy.sh and by
# deploy/test-install.sh, so the test installs exactly what a deploy would.
#
#   deploy/stage.sh <amd64|arm64> <stage-dir>
set -euo pipefail

if [[ $# -ne 2 ]]; then
	echo "usage: deploy/stage.sh <amd64|arm64> <stage-dir>" >&2
	exit 2
fi
goarch=$1
stage=$2

cd "$(git rev-parse --show-toplevel)"

rm -rf "$stage"
mkdir -p "$stage/scripts"
CGO_ENABLED=0 GOOS=linux GOARCH="$goarch" go build -trimpath -o "$stage/sjantolin" ./cmd/sjantolin
cp .env.production deploy/install.sh deploy/backup.sh deploy/Caddyfile \
	deploy/sjantolin.service deploy/sjantolin-backup.service deploy/sjantolin-backup.timer \
	"$stage/"

# The world map without dev-map.jsonl's bootstrap command, which would create
# the well-known Ecce test account. The real bootstrap runs on the server.
map="$stage/scripts/map-expansion.jsonl"
grep -v '"do":"bootstrap"' scripts/dev-map.jsonl >"$map"
if grep -q '"do":"bootstrap"' "$map" || ! grep -q '"do":"paint"' "$map" ||
	grep -v -e '^[[:space:]]*$' -e '^[[:space:]]*#' -e '"do":"paint"' "$map" | grep -q .; then
	echo "stage: scripts/dev-map.jsonl no longer reduces to paint commands; update deploy/stage.sh" >&2
	exit 1
fi
