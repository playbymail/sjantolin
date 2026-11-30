#!/bin/sh
# Writes a dated copy of the production database and deletes copies older
# than KEEP_DAYS. Run by sjantolin-backup.service as the sjantolin user; the
# copy is made by the game's own backup command (SQLite VACUUM INTO), which is
# safe while the server runs. See DEPLOY.md.
set -eu

BACKUPS=/var/lib/sjantolin/backups
KEEP_DAYS=14

umask 027
mkdir -p "$BACKUPS"
# The game reads .env.production, which names the database, from here.
cd /opt/sjantolin
./sjantolin -env production backup "$BACKUPS/sjantolin-$(date -u +%Y%m%dT%H%M%SZ).db"
find "$BACKUPS" -name 'sjantolin-*.db' -type f -mtime +"$KEEP_DAYS" -delete
