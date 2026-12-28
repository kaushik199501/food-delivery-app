#!/usr/bin/env bash
# Database backup (#31): one compressed pg_dump of the whole database (all
# service schemas), kept locally and, when BACKUP_S3_URI is set, copied to S3.
#
#   DATABASE_URL      database to dump (default: the local dev database)
#   BACKUP_DIR        where dumps are written (default: ./backups)
#   BACKUP_S3_URI     optional, e.g. s3://my-bucket/db (needs the aws CLI)
#   BACKUP_KEEP_DAYS  local dumps older than this are deleted (default 14);
#                     S3 retention is a bucket lifecycle rule, see the runbook.
#
# Production also has RDS automated snapshots and point-in-time recovery;
# this dump is the independent copy we can restore anywhere.
set -euo pipefail

DATABASE_URL="${DATABASE_URL:-postgres://delivery:delivery@localhost:5432/delivery?sslmode=disable}"
BACKUP_DIR="${BACKUP_DIR:-./backups}"
KEEP_DAYS="${BACKUP_KEEP_DAYS:-14}"

mkdir -p "$BACKUP_DIR"
stamp="$(date -u +%Y%m%dT%H%M%SZ)"
file="$BACKUP_DIR/delivery-$stamp.dump"

# -Fc: compressed and restorable table by table. Write to a temp name first so
# a half-written dump is never mistaken for a good one.
pg_dump --format=custom --compress=6 --no-owner --file="$file.part" "$DATABASE_URL"
mv "$file.part" "$file"
pg_restore --list "$file" >/dev/null # the archive reads back
echo "backup: wrote $file ($(du -h "$file" | cut -f1))"

if [[ -n "${BACKUP_S3_URI:-}" ]]; then
  aws s3 cp --only-show-errors --sse AES256 "$file" "${BACKUP_S3_URI%/}/$(basename "$file")"
  echo "backup: copied to ${BACKUP_S3_URI%/}/$(basename "$file")"
fi

find "$BACKUP_DIR" -name 'delivery-*.dump' -mtime +"$KEEP_DAYS" -print -delete | sed 's/^/backup: removed old /'
