#!/usr/bin/env bash
# Restore check (#31): a backup only counts once it has been restored. This
# restores a dump into a scratch database next to the real one, checks it,
# and drops the scratch database again.
#
#   restore-check.sh [dump]   default: the newest dump in BACKUP_DIR
#   DATABASE_URL              server to restore on (only a scratch database is touched)
#
# Checks: the migration version is clean, key tables have rows, and the
# ledger balances to zero paise (every debit has its credit).
set -euo pipefail

DATABASE_URL="${DATABASE_URL:-postgres://delivery:delivery@localhost:5432/delivery?sslmode=disable}"
BACKUP_DIR="${BACKUP_DIR:-./backups}"
dump="${1:-$(ls -1t "$BACKUP_DIR"/delivery-*.dump 2>/dev/null | head -1)}"
[[ -n "$dump" && -f "$dump" ]] || { echo "restore-check: no dump found (run make backup)" >&2; exit 1; }

base="${DATABASE_URL%/*}"
rest="${DATABASE_URL##*/}"
query=""
[[ "$rest" == *\?* ]] && query="?${rest#*\?}"
scratch="restore_check_$(date +%s)"
admin_url="$base/postgres$query"
scratch_url="$base/$scratch$query"

cleanup() { psql -q "$admin_url" -c "DROP DATABASE IF EXISTS $scratch WITH (FORCE)" >/dev/null 2>&1 || true; }
trap cleanup EXIT

echo "restore-check: restoring $dump into $scratch"
psql -q "$admin_url" -c "CREATE DATABASE $scratch"
pg_restore --no-owner --exit-on-error --dbname="$scratch_url" "$dump"

q() { psql -tAq "$scratch_url" -c "$1"; }
fail=0
check() { # name, value, ok-test
  if eval "$3"; then echo "  ok    $1: $2"; else echo "  FAIL  $1: $2"; fail=1; fi
}

mig="$(q "SELECT version || CASE WHEN dirty THEN ' (dirty)' ELSE '' END FROM schema_migrations")"
check "migration version" "$mig" '[[ "$mig" =~ ^[0-9]+$ ]]'
for t in identity.users catalog.restaurants catalog.menu_items orders.orders ledger.entries; do
  n="$(q "SELECT count(*) FROM $t")"
  check "rows in $t" "$n" '[[ "$n" -gt 0 ]]'
done
bal="$(q "SELECT coalesce(sum(amount_paise), 0) FROM ledger.postings")"
check "ledger trial balance (paise)" "$bal" '[[ "$bal" == 0 ]]'
off="$(q "SELECT count(*) FROM (SELECT entry_id FROM ledger.postings GROUP BY entry_id HAVING sum(amount_paise) <> 0) x")"
check "unbalanced ledger entries" "$off" '[[ "$off" == 0 ]]'

if [[ $fail -ne 0 ]]; then echo "restore-check: FAILED"; exit 1; fi
echo "restore-check: passed"
