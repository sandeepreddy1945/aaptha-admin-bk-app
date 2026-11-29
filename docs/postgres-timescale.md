# PostgreSQL and TimescaleDB Storage

The backend runs two database engines in Docker. Standard PostgreSQL is the primary store for full user profiles and location records, including a comma-separated role value in `user_profiles.role`. Firestore retains minimal user identity/access metadata and the `role`/`roles` values used by authorization; Firebase Authentication remains the identity provider. TimescaleDB receives a replica of location records and maintains its own time-series aggregates. Location API reads come from standard PostgreSQL; location writes update PostgreSQL first and then TimescaleDB.

| Data | Primary/source | Copy or derived data |
| --- | --- | --- |
| Firebase identities and credentials | Firebase Authentication | No password/token copy. |
| User profile details and role string | Standard PostgreSQL `user_profiles` | Firestore `users/{emailId}` stores identity/access metadata plus role fields used by authorization. |
| Location records | Standard PostgreSQL `location_records` | TimescaleDB `location_records` hypertable replica. |
| Location summaries | PostgreSQL materialized views | TimescaleDB continuous aggregates, refreshed by policies. |

User-profile CRUD writes full profiles to PostgreSQL first, storing assigned roles as a comma-separated `user_profiles.role` string, then synchronizes identity/access metadata and role representations to Firestore. Firestore retains the array and legacy string forms used by authorization; profile status is kept in PostgreSQL and mirrored as access metadata. Existing full Firestore profiles are imported at Gin and MCP startup with an insert-only operation; only after a successful PostgreSQL import is the Firestore document replaced with its minimal identity/access representation. Existing PostgreSQL profiles are never overwritten from Firestore, so later startups cannot restore stale profile values. This process is idempotent and can resume after a partial failure. These cross-store writes are not transactions; a failed Firestore update after a PostgreSQL write returns a partial-mutation error and should be retried after verifying the record. Location API writes update PostgreSQL and then mirror to TimescaleDB; startup also syncs PostgreSQL records to TimescaleDB. Existing Firestore location documents and records in a previous Timescale-only setup are not automatically imported into the new PostgreSQL primary; backfill them separately if required.

The standard PostgreSQL aggregate SQL uses portable `date_trunc` and materialized views. Timescale-specific SQL uses `time_bucket`, continuous aggregates, and scheduled refresh policies. Their Goose migration histories and folders are independent.

## Files and Compose services

- `docker/postgres/compose.yaml` starts the standard `postgres:16` image with its own persistent volume and loopback-bound port.
- `docker/timescale/compose.yaml` starts `timescale/timescaledb:latest-pg16` with its separate volume, port, and existing Timescale settings.
- `sql/postgres/` contains the standard PostgreSQL schema, profile/access-status migrations, and materialized aggregate views. Migration `00004_user_roles_in_firestore.sql` removes legacy `role` and `roles` columns after profile import behavior is deployed; apply it before starting updated binaries.
- `sql/timescale/` contains the Timescale hypertable and continuous aggregates.
- Docker pulls the images; no image archive is committed to the repository.

## Configure both databases

Set **different strong passwords** for the two local databases in `.env.local`, the active local profile file. Production uses explicit database URLs from the deployment secret manager.

```dotenv
# Standard PostgreSQL: primary user profiles and primary location records
AAPTHA_POSTGRES_DB=aaptha_admin
AAPTHA_POSTGRES_USER=aaptha_admin
AAPTHA_POSTGRES_PASSWORD=choose-a-strong-postgres-password
AAPTHA_POSTGRES_HOST=localhost
AAPTHA_POSTGRES_PORT=5433
AAPTHA_DATABASE_URL=

# TimescaleDB: location replica and Timescale-specific aggregates
POSTGRES_DB=aaptha_admin
POSTGRES_USER=aaptha_admin
POSTGRES_PASSWORD=choose-a-different-strong-timescale-password
POSTGRES_HOST=localhost
POSTGRES_PORT=5432
AAPTHA_TIMESCALE_DATABASE_URL=
```

If either URL is blank in the local profile, the Go config constructs a local URL from its corresponding variables. The production profile requires explicit URLs and never falls back to localhost. For managed databases, configure `AAPTHA_DATABASE_URL` and `AAPTHA_TIMESCALE_DATABASE_URL` with the correct TLS mode, such as `sslmode=require`. Percent-encode reserved characters in URL passwords. Keep production secrets in a secret manager; never commit real credentials.

## Start the containers

Run from the backend project root after setting both passwords. Start each service with its own Compose file:

```sh
docker compose --env-file .env.local -f docker/postgres/compose.yaml up -d
docker compose --env-file .env.local -f docker/timescale/compose.yaml up -d
```

Check readiness and logs independently:

```sh
docker compose --env-file .env.local -f docker/postgres/compose.yaml ps
docker compose --env-file .env.local -f docker/timescale/compose.yaml ps
docker compose --env-file .env.local -f docker/postgres/compose.yaml logs -f postgres
docker compose --env-file .env.local -f docker/timescale/compose.yaml logs -f timescaledb
```

The standard PostgreSQL host port is `5433`; TimescaleDB is on `5432`. Both are bound to `127.0.0.1` and have separate persistent volumes. `docker compose down -v` run with either Compose file deletes that service's volume and all its data. The Timescale service retains the PostgreSQL 16 image line and its existing Timescale settings; pin an approved immutable image tag for controlled deployments.

## Apply Goose migrations

Apply each migration set to its matching database. The app does not create or migrate the schema automatically. Export local `.env.local` variables in the same shell before building the DSNs:

```sh
set -a
. ./.env.local
set +a

PG_DSN="host=127.0.0.1 port=${AAPTHA_POSTGRES_PORT} user=${AAPTHA_POSTGRES_USER} password=${AAPTHA_POSTGRES_PASSWORD} dbname=${AAPTHA_POSTGRES_DB} sslmode=disable"
TS_DSN="host=127.0.0.1 port=${POSTGRES_PORT} user=${POSTGRES_USER} password=${POSTGRES_PASSWORD} dbname=${POSTGRES_DB} sslmode=disable"

goose -dir ./sql/postgres postgres "$PG_DSN" up
goose -dir ./sql/timescale postgres "$TS_DSN" up
```

Check status independently:

```sh
goose -dir ./sql/postgres postgres "$PG_DSN" status
goose -dir ./sql/timescale postgres "$TS_DSN" status
```

The migration folders intentionally have separate version tables. Do not run `goose -dir ./sql` against both engines or apply a Timescale migration to standard PostgreSQL. Add normal PostgreSQL migrations under `sql/postgres/`; add migrations that use Timescale functions/extensions under `sql/timescale/`.

If the previous root-level migrations were already applied to an existing Timescale volume, back up the volume and check its Goose status before applying these new per-database migrations. The new migration histories do not automatically transform or move existing data. Do not remove volumes as a migration shortcut.

## Standard PostgreSQL schema and aggregates

### User mirror

`user_profiles.email_id` is the primary key and stores the complete user profile, identity UID, account/employment state, profile timestamps, and assigned roles in the comma-separated `role` text column. Firestore `users/{emailId}` contains only UID/email, display name/photo URL, created/updated timestamps, role assignment(s), account status, and required access metadata. `user_status_history` and its trigger record account/employment transitions. Firebase Auth credentials are not copied to this database.

On startup, the importer reads profile-bearing Firestore documents, including displayName-only records, inserts those profiles with `ON CONFLICT (email_id) DO NOTHING`, saves roles as a comma-separated PostgreSQL value, and compacts documents only when a PostgreSQL row exists. Identity-only documents without a display name or profile row remain in Firestore. Thus it never replaces an existing PostgreSQL profile with stale Firestore values. Migration `00004_user_roles_in_firestore.sql` drops the legacy role columns; `00005_user_role_text.sql` adds back the single text column. Back up PostgreSQL and Firestore before deploying; apply Goose migrations before the new backend binaries, then verify imported profile counts and access roles. If Firestore compaction fails, the process exits and the retained profile document will be retried next startup.

A Firestore access-metadata error after a PostgreSQL profile mutation is a partial mutation. Retry the same request after checking the profile; same-UID creation is idempotent and does not overwrite an already existing profile.

### Primary location records

`location_records.location_id` is the primary key. The API reads from and writes to this table. `lat` maps to `latitude`, `log` to `longitude`, and `generatedAt` to `generated_at`. `record_inserted_at` and `received_at` are database timestamps; `generated_at` is the client/event time. Indexes cover UID and employee ID by time.

### PostgreSQL aggregate views

`sql/postgres/00003_location_aggregates.sql` creates hourly and daily materialized views using standard PostgreSQL `date_trunc`; it has no Timescale extension dependency. Materialized views do not refresh automatically. After the initial data load, refresh them manually:

```sql
REFRESH MATERIALIZED VIEW location_hourly_aggregates;
REFRESH MATERIALIZED VIEW location_daily_aggregates;
```

Example query:

```sql
SELECT bucket, sample_count, average_latitude, average_longitude,
       average_accuracy_meters, on_shift_sample_count
FROM location_hourly_aggregates
WHERE employee_id = 'AAP-1001'
  AND bucket >= now() - INTERVAL '7 days'
ORDER BY bucket DESC;
```

For this low-volume dataset, standard PostgreSQL may be sufficient; refresh the materialized views on the schedule your application requires.

## TimescaleDB location replica and aggregates

`sql/timescale/00001_create_location_hypertable.sql` enables the Timescale extension and creates a `location_records` hypertable partitioned by `generated_at` in seven-day chunks. The composite primary key `(location_id, generated_at)` includes the partition key, as required by Timescale unique-index constraints. Each Timescale row keeps its own database insertion/receive timestamps.

`sql/timescale/00002_location_continuous_aggregates.sql` creates hourly/daily continuous aggregates over the same location fields. Hourly refresh runs every 15 minutes over the previous 30 days, ending one hour behind now. Daily refresh runs hourly over the previous 365 days, ending one day behind now. These queries use Timescale-specific `time_bucket` and refresh-policy functions; do not run them on standard PostgreSQL.

Example query:

```sql
SELECT bucket, sample_count, average_latitude, average_longitude,
       average_accuracy_meters, on_shift_sample_count
FROM location_hourly_aggregates
WHERE employee_id = 'AAP-1001'
  AND bucket >= now() - INTERVAL '7 days'
ORDER BY bucket DESC;
```

No raw-location retention policy is enabled. Aggregates do not delete raw records. Monitor both volumes and configure backups/retention before production use.

## Run Gin and MCP

After configuring Firebase, starting both databases, and applying both migration sets, start Gin:

```sh
AAPTHA_ENV=local go run .
# Production/cloud:
AAPTHA_ENV=prod go run .
```

Or build binaries:

```sh
mkdir -p bin
go build -o bin/aaptha-admin-api .
go build -o bin/aaptha-admin-mcp ./cmd/mcp-server
AAPTHA_ENV=local ./bin/aaptha-admin-api
# Production/cloud:
AAPTHA_ENV=prod ./bin/aaptha-admin-api
```

The Gin API requires both databases and synchronizes existing PostgreSQL location rows to TimescaleDB at startup. MCP manages user profiles only; it requires Firestore and standard PostgreSQL, but does not connect to TimescaleDB. Launch MCP through a trusted host from the project root with `AAPTHA_ENV=local` or `AAPTHA_ENV=prod`; see [`mcp-server.md`](./mcp-server.md) for host configuration and mutation safeguards.
