# Backups and restore

Everything that matters is in one Postgres database (one schema per service). Files (KYC
documents, complaint photos, dish photos) live in S3 in production, with versioning on.

## What runs

| Copy | How | Kept |
|---|---|---|
| RDS automated backups | Turned on in RDS, point-in-time recovery to any second | 7 days (set 14 in production) |
| Nightly dump | `scripts/backup.sh` from a cron job or scheduled task, to `BACKUP_S3_URI` | S3 lifecycle rule: 35 days, then delete |
| Restore check | `scripts/restore-check.sh` weekly, after the dump | Fails loudly if a dump can't be restored |

Nightly, on the server or a scheduled task that can reach the database:

```sh
DATABASE_URL=postgres://...  BACKUP_DIR=/var/backups/delivery  BACKUP_S3_URI=s3://<bucket>/db \
  ./scripts/backup.sh && ./scripts/restore-check.sh
```

The S3 bucket should block public access, use default encryption, and have a lifecycle rule
that deletes objects under `db/` after 35 days. The `pg_dump` client must be the same major
version as the server or newer (Postgres 16 today).

Locally: `make backup` then `make restore-check` (dumps go to `./backups/`, which git ignores).

## What the restore check proves

It restores the dump into a scratch database on the same server (never touches the real one),
then checks:

- the migration version is there and not dirty,
- users, restaurants, menu items, orders and ledger entries have rows,
- the ledger's postings add up to zero paise, and no single entry is unbalanced.

The scratch database is dropped at the end, also when a check fails.

## Restoring for real

1. **Decide the point in time.** For a bad deploy or a mistaken delete, RDS point-in-time
   recovery to a minute before it is usually best. For a lost region or account, use the newest
   dump in S3.
2. **Stop writes.** Scale the services to zero (or stop the compose stack) so nothing writes
   to the old database while you switch.
3. **Restore into a new database**, never over the old one:
   - RDS: *Restore to point in time* creates a new instance; or
   - dump: `createdb delivery_restored && pg_restore --no-owner -d <new url> delivery-<stamp>.dump`.
4. **Check it**: `DATABASE_URL=<new server url> ./scripts/restore-check.sh <dump>` for a dump,
   or run the same SQL checks by hand against the restored instance.
5. **Point the services at it** (`DATABASE_URL` in the deploy env) and start them. Migrations
   run on start and do nothing if the version already matches.
6. **Clear Redis** (`FLUSHDB` on the app database): cached menus and sessions may describe data
   that no longer exists. People stay signed in through their refresh tokens if those were in
   the restored data; otherwise they sign in again.
7. **Kafka**: events written after the restore point are replayed by consumers that had already
   seen them; every consumer is idempotent (the ledger's `UNIQUE (kind, order_id)`, notify's
   message keys), so this is safe. Events in the outbox that never reached Kafka are sent again.
8. Keep the old database for a week before deleting it.

## Account erasures after a restore

A restore can bring back an account that was deleted after the restore point. After any
restore, re-run erasure for every account deleted since then: the list is in the newest dump's
`privacy.erasures` (or in the audit log), and `POST /v1/me/delete` can't be used for someone
else, so set `identity.users.status = 'deleted'` and insert their `privacy.erasures` row; the
services' erasure workers do the rest within a minute.
