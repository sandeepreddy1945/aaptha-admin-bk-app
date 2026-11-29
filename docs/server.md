# Aaptha Admin Backend: Server Guide

This guide covers server configuration, starting the Gin API, authenticated HTTP requests, CSV uploads, and Remote Config. PostgreSQL is the source of truth for full user profiles and stores assigned roles as a comma-separated `user_profiles.role` value; Firestore `users/{emailId}` retains Firebase identity, display metadata, assigned roles, account status, and required access metadata for authorization. Firebase Authentication remains the identity provider. Profile-bearing Firestore users (including displayName-only records) are imported idempotently before their documents are reduced at Gin and MCP startup; later starts never overwrite existing PostgreSQL profile details from Firestore. Location records are stored primarily in PostgreSQL and copied to TimescaleDB for aggregates. The machine-readable API contract and cURL examples are in [`openapi.json`](./openapi.json). For Compose, Goose migrations, aggregate strategies, and data flow, see [`postgres-timescale.md`](./postgres-timescale.md).

## Requirements

- Go 1.27.3 or compatible toolchain.
- A Firebase project with Firestore and Firebase Authentication enabled.
- Local standard PostgreSQL and TimescaleDB instances (or compatible managed databases); PostgreSQL stores profiles and primary location records, TimescaleDB stores the location replica and time-series aggregates.
- Redis for best-effort user profile caching; PostgreSQL remains the source of truth and serves reads when Redis is unavailable.
- Firebase Admin credentials with the required Firestore/Auth permissions. If Remote Config is enabled, also grant permission to read the Firebase Remote Config server template.
- A Firebase Authentication ID token for protected HTTP requests.

## Configure the environment

Run commands from the backend project root. `AAPTHA_ENV=local` selects `.env.local` (the default profile); `AAPTHA_ENV=prod` selects `.env.prod`. Edit the existing ignored profile file directly; the app no longer reads a generic `.env` file.

Local Firebase Admin calls use the Auth and Firestore emulators configured by `.env.local`; Remote Config is disabled locally because the emulator does not provide that service. Production clears emulator endpoints and uses the cloud project with workload identity/Application Default Credentials or explicitly configured credentials. Do not commit either real profile file or service-account keys.

For production, prefer workload identity / Application Default Credentials. When running outside Google Cloud, set a protected service-account file path in `.env.prod` or through the process environment:

```dotenv
AAPTHA_CREDENTIALS_FILE=/secure/path/firebase-admin.json
# Alternative ADC variable:
GOOGLE_APPLICATION_CREDENTIALS=/secure/path/firebase-admin.json
```

The profile files contain the values for each environment. Common settings:

| Setting | Default | Purpose |
| --- | --- | --- |
| `AAPTHA_ENV` | `local` | Selects `.env.local` or `.env.prod`; production clears Firebase emulator host variables. |
| `AAPTHA_ADDRESS` | `:7070` | Gin HTTP listen address. |
| `AAPTHA_PROJECT_ID` | `aaptha-mob-app` in the supplied profiles | Firebase project ID used by Auth and Firestore. |
| `FIRESTORE_EMULATOR_HOST` | `127.0.0.1:8080` in `.env.local` | Firestore emulator endpoint; required locally and cleared in production. |
| `FIREBASE_AUTH_EMULATOR_HOST` | `127.0.0.1:9099` in `.env.local` | Auth emulator endpoint; required locally and cleared in production. |
| `AAPTHA_DATABASE_URL` | empty | Standard PostgreSQL URL; local can build it from `AAPTHA_POSTGRES_*`, while prod requires an explicit URL. |
| `AAPTHA_POSTGRES_DB` | `aaptha_admin` | Local standard PostgreSQL database name. |
| `AAPTHA_POSTGRES_USER` | `aaptha_admin` | Local standard PostgreSQL user. |
| `AAPTHA_POSTGRES_PASSWORD` | empty | Required by the standard PostgreSQL Compose service and local URL construction. |
| `AAPTHA_POSTGRES_HOST` | `localhost` | Host for the local standard PostgreSQL URL. |
| `AAPTHA_POSTGRES_PORT` | `5433` | Local standard PostgreSQL host port. |
| `AAPTHA_TIMESCALE_DATABASE_URL` | empty | TimescaleDB URL; local can build it from `POSTGRES_*`, while prod requires an explicit URL. |
| `AAPTHA_REDIS_URL` | empty | Optional Redis URL for user-profile cache; empty disables caching. Use a deployment secret for production credentials. |
| `AAPTHA_USER_CACHE_TTL` | `1800m` | Lifetime of cached profile records. Cache reads fall back to PostgreSQL on a miss or Redis error. |
| `POSTGRES_DB` | `aaptha_admin` | Local TimescaleDB database name. |
| `POSTGRES_USER` | `aaptha_admin` | Local TimescaleDB user. |
| `POSTGRES_PASSWORD` | empty | Required by the TimescaleDB Compose service and local URL construction. |
| `POSTGRES_HOST` | `localhost` | Host for the local TimescaleDB URL. |
| `POSTGRES_PORT` | `5432` | Local TimescaleDB host port. |
| `AAPTHA_CREDENTIALS_FILE` | empty | Explicit Admin SDK service-account JSON path. |
| `GOOGLE_APPLICATION_CREDENTIALS` | empty | Google ADC credential path; workload identity is also supported. |
| `AAPTHA_AUTH_ENABLED` | `true` | Verifies Firebase Bearer ID tokens and enforces roles. Set `false` only for isolated local development; this makes API routes unauthenticated. |
| `AAPTHA_CHECK_TOKEN_REVOKED` | `false` | Also checks Firebase token revocation (adds an Auth lookup). |
| `AAPTHA_ALLOWED_ORIGINS` | Profile-specific | Comma-separated CORS allowlist; set the deployed UI origin(s) in `.env.prod`. |
| `AAPTHA_MAX_CSV_BYTES` | `10485760` | CSV/multipart request limit in bytes (10 MiB). |
| `AAPTHA_MAX_CSV_ROWS` | `5000` | Maximum CSV data rows. |
| `AAPTHA_REMOTE_CONFIG_ENABLED` | `false` local, `true` prod | Initializes the Firebase Remote Config server-template client; local emulator profile forces it off. |
| `AAPTHA_REMOTE_CONFIG_CACHE_TTL` | `15m` | In-process template cache refresh interval. |
| `AAPTHA_REMOTE_CONFIG_KEYS` | In profile file | Explicit allowlist of string parameters returned by the API. |
| `AAPTHA_MCP_ALLOW_MUTATIONS` | `false` | Enables MCP user mutation tools only when explicitly set to `true`. |
| `AAPTHA_MCP_OPERATOR_UID` | empty | Approved admin profile UID required when MCP mutations are enabled. |

The ignored `.env.local` and `.env.prod` hold profile-specific settings and are the only runtime environment files. Never put private keys or service-account JSON in either profile, source control, API responses, or logs. Redis caches full PostgreSQL profile records, which may include sensitive fields; require authentication, restrict network access, and use a short TTL. Local profile routes Firebase Admin Auth/Firestore calls to the emulators and forces Remote Config off; production profile clears emulator endpoints and connects to the cloud project. The backend's Go Admin SDK reads a **Remote Config server template** in production; that is distinct from the client template used by the browser Firebase SDK. If no server template can be fetched, the API returns its built-in defaults with `source: "default"`. PostgreSQL is the source of truth for user profile details and all profile CRUD writes. Its `user_profiles.role` column stores roles as a comma-separated string. Firestore `users/{emailId}` contains UID, normalized email identifiers, display name/photo URL, creation/update timestamps, assigned `role`/`roles`, account status, and middleware-required employment status metadata; Firestore role values continue to drive authorization and are synchronized with PostgreSQL. Firebase Authentication remains the identity provider. Location CRUD reads/writes the primary PostgreSQL table and mirrors mutations to TimescaleDB for aggregation; neither database is written to Firestore.

## Start the server

For local development, start the emulator if it is not already running, then run Gin with the local profile:

```sh
docker compose --env-file .env.local -f docker/firebase/compose.yaml up -d
docker compose --env-file .env.local -f docker/redis/compose.yaml up -d
AAPTHA_ENV=local go run .
```

For the production/cloud profile, run from a deployment environment with `.env.prod` configured and production database URLs provided:

```sh
AAPTHA_ENV=prod go run .
```

Before the first run, start both databases and apply each Goose migration set to its matching database. PostgreSQL migrations include `00004_user_roles_in_firestore.sql` and `00005_user_role_text.sql`; the latter restores one comma-separated `role` text column after the former removes the old role columns. On first startup, Gin and MCP import profile-bearing Firestore users, including displayName-only records, into PostgreSQL with `ON CONFLICT DO NOTHING`, then replace each imported Firestore document with the minimal identity/access fields. Identity-only documents without a display name or existing PostgreSQL row remain in Firestore. Roles from either a Firestore string or array are normalized to a comma-separated PostgreSQL role value. This migration can be retried safely; a failure leaves unprocessed full Firestore documents intact, and existing PostgreSQL profile details are never replaced by later startup imports. See [`postgres-timescale.md`](./postgres-timescale.md) for commands and recovery details. The Gin API requires PostgreSQL and TimescaleDB to be reachable and both schemas to be migrated before it starts.

Expected startup log:

```text
Aaptha Admin API listening on :7070
```

Build the Gin API and MCP server as standalone binaries:

```sh
mkdir -p bin
go build -o bin/aaptha-admin-api .
go build -o bin/aaptha-admin-mcp ./cmd/mcp-server
```

Run the Gin binary from the project root and select its profile explicitly:

```sh
AAPTHA_ENV=local ./bin/aaptha-admin-api
# Production/cloud profile:
AAPTHA_ENV=prod ./bin/aaptha-admin-api
```

The MCP binary also needs the project root as its working directory. Set `AAPTHA_ENV=local` or `AAPTHA_ENV=prod` in the MCP host environment to select the matching profile. It speaks stdio and should normally be launched by your MCP host using `./bin/aaptha-admin-mcp`; see [`mcp-server.md`](./mcp-server.md) for host configuration.

The server handles SIGINT/SIGTERM and attempts a graceful shutdown. Verify the process is responding:

```sh
curl --include http://localhost:7070/healthz
```

Expected response:

```http
HTTP/1.1 200 OK
Content-Type: application/json; charset=utf-8

{"status":"ok"}
```

`/healthz` is a liveness check only; it does not test Firebase, Firestore, PostgreSQL, or TimescaleDB connectivity.

## Firebase authentication and authorization

Get a fresh Firebase ID token in the frontend and send it as a Bearer token:

```ts
const idToken = await auth.currentUser?.getIdToken()
if (!idToken) throw new Error("Sign-in required")

const response = await fetch(`${process.env.NEXT_PUBLIC_BACKEND_URL}/api/v1/users`, {
  headers: { Authorization: `Bearer ${idToken}` },
})
```

For cURL examples, export a token copied from a trusted local development flow:

```sh
export FIREBASE_ID_TOKEN='paste-a-short-lived-firebase-id-token-here'
```

Do not place a real ID token in shell history, documentation, or source control. Authenticated API routes return `401` for a missing/invalid token. User and location reads require an approved account with `admin` or `hr`; administrative mutations require `admin`, while full profile PUT/PATCH operations permit `admin` or `hr`. `GET/PATCH /api/v1/users/{emailId}/profile` permits an approved user to access only their own profile, with `admin`/`hr` allowed to access any profile; this safe profile endpoint returns masked Aadhaar and its patch operation cannot change identity, employee ID, Aadhaar, status, or roles. Role checks combine Firebase custom claims with the assigned `role`/`roles` from Firestore `users/{emailId}` and account/employment status from PostgreSQL. Full profile APIs return PostgreSQL profile data with role data hydrated from Firestore. Pending/rejected profiles are denied. `GET /api/v1/remote-config` accepts any authenticated Firebase account.

## HTTP API quick examples

Set the base URL and token once:

```sh
export API_BASE_URL=http://localhost:7070
export FIREBASE_ID_TOKEN='your-token'
```

### Users

List profiles (admin/hr):

```sh
curl --include --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  "${API_BASE_URL}/api/v1/users"
```

Get a profile by email (admin/hr):

```sh
curl --include --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  "${API_BASE_URL}/api/v1/users/ravi.kumar%40example.test"
```

Read the current authenticated user's effective roles:

```sh
curl --include --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" "${API_BASE_URL}/api/v1/auth/me"
```

Get a profile by employee ID (admin/hr):

```sh
curl --include --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" "${API_BASE_URL}/api/v1/users/by-employee-id/AAP-1001"
```

Create a profile (admin):

```sh
curl --include --request POST \
  --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  --header 'Content-Type: application/json' \
  --data '{"emailId":"ravi.kumar@example.test","firstName":"Ravi","middleName":"","lastName":"Kumar","alternateEmail":"","primaryPhone":"+91 98765 43210","secondaryPhone":"","address":"Bengaluru, Karnataka","employeeId":"AAP-1001","role":"employee","accountStatus":"approved"}' \
  "${API_BASE_URL}/api/v1/users"
```

Replace/update a profile (admin; PUT and PATCH use the same full-payload semantics):

```sh
curl --include --request PUT \
  --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  --header 'Content-Type: application/json' \
  --data '{"firstName":"Ravi","middleName":"","lastName":"Kumar","alternateEmail":"","primaryPhone":"+91 98765 43210","secondaryPhone":"","address":"Bengaluru, Karnataka","employeeId":"AAP-1001","role":"employee","accountStatus":"approved"}' \
  "${API_BASE_URL}/api/v1/users/ravi.kumar%40example.test"
```

Set access roles (admin):

```sh
curl --include --request PATCH \
  --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  --header 'Content-Type: application/json' \
  --data '{"roles":["admin","hr"]}' \
  "${API_BASE_URL}/api/v1/users/jane%40example.test/roles"
```

Deactivate/reactivate by employee ID (admin):

```sh
curl --include --request POST \
  --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  --header 'Content-Type: application/json' \
  --data '{"employeeId":"AAP-1001"}' \
  "${API_BASE_URL}/api/v1/users/deactivate-by-employee-id"

curl --include --request POST \
  --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  --header 'Content-Type: application/json' \
  --data '{"employeeId":"AAP-1001"}' \
  "${API_BASE_URL}/api/v1/users/activate-by-employee-id"
```

Delete the profile document (admin; does not delete Firebase Authentication account):

```sh
curl --include --request DELETE \
  --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  "${API_BASE_URL}/api/v1/users/ravi.kumar%40example.test"
```

Bulk upload CSV (admin):

```csv
emailId,firstName,middleName,lastName,primaryPhone,address,employeeId,role,accountStatus
ravi.kumar@example.test,Ravi,,Kumar,+91 98765 43210,"Bengaluru, Karnataka",AAP-1001,employee,approved
```

```sh
curl --include --request POST \
  --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  --form 'file=@users.csv;type=text/csv' \
  "${API_BASE_URL}/api/v1/users/bulk"
```

Example success response:

```json
{"imported":1}
```

Required CSV columns are `emailId` or `email` and either `firstName` or `displayName`; `lastName` may be empty or omitted. Supported optional headers: `uid`, `middleName`, `alternateEmail`, `primaryPhone`, `secondaryPhone`, `phoneNumber`, `address`, `employeeId`, `aadhaarNumber`, `role`, `accountStatus`, `displayName`, and `photoURL`. Header matching ignores case, spaces, underscores, and hyphens. Invalid rows return `400` with row-level errors before writes; a Firestore failure during multiple batch commits may leave earlier batches saved.

### Locations

Read locations (admin/hr):

```sh
curl --include --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  "${API_BASE_URL}/api/v1/locations"
```

Create a location (admin):

```sh
curl --include --request POST \
  --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  --header 'Content-Type: application/json' \
  --data '{"uid":"firebase-uid-1001","employeeId":"AAP-1001","name":"Ravi Kumar","email":"ravi.kumar@example.test","phone":"+91 98765 43210","role":"employee","lat":12.9731,"log":77.5902,"accuracyMeters":8.5,"batteryStatus":82,"isOnShift":true,"shiftStartedAt":"09:00 AM","generatedAt":"2026-11-23T09:30:00Z"}' \
  "${API_BASE_URL}/api/v1/locations"
```

Get, replace, or delete one record (use the `id` returned by POST; reads admin/hr, mutations admin):

```sh
curl --include --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  "${API_BASE_URL}/api/v1/locations/loc-1001"

curl --include --request PUT \
  --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  --header 'Content-Type: application/json' \
  --data '{"uid":"firebase-uid-1001","employeeId":"AAP-1001","lat":12.974,"log":77.591,"accuracyMeters":7,"batteryStatus":80,"isOnShift":true,"generatedAt":"2026-11-23T09:35:00Z"}' \
  "${API_BASE_URL}/api/v1/locations/loc-1001"

curl --include --request DELETE \
  --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  "${API_BASE_URL}/api/v1/locations/loc-1001"
```

The app's existing location shape calls longitude `log`; the API preserves that field name. Latitude must be between -90 and 90, longitude between -180 and 180, battery between 0 and 100, and a supplied `generatedAt` cannot be more than five minutes in the future.

### Remote Config

Fetch the allowlisted Remote Config values (any authenticated user):

```sh
curl --include --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  "${API_BASE_URL}/api/v1/remote-config"
```

Example response:

```json
{
  "parameters": {
    "organization_name": "Aaptha",
    "chatbot_title": "Ask Aaptha Elder Care",
    "profile_cache_ttl_hours": "6"
  },
  "source": "server-template",
  "fetchedAt": "2026-11-23T10:00:00Z"
}
```

`source` is `server-template`, `stale`, `default`, or `disabled`. The backend returns only keys from `AAPTHA_REMOTE_CONFIG_KEYS`; values are strings. Configure and publish the corresponding Firebase **server-side** Remote Config template. The browser SDK continues using the Firebase client template independently.

## Run the MCP server

The user-management MCP server is a separate stdio process; it does not use the Gin port. Select the same profile as Gin:

```sh
AAPTHA_ENV=local go run ./cmd/mcp-server
AAPTHA_ENV=prod go run ./cmd/mcp-server
```

MCP tools are read-only by default. For configuration, tool schemas, mutation safeguards, MCP-client setup, and examples, see [`mcp-server.md`](./mcp-server.md). Firebase project setup, Admin SDK credentials, user ID-token retrieval, and endpoint authentication are covered in [`firebase-setup.md`](./firebase-setup.md).
