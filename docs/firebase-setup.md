# Firebase Setup for the Gin API and MCP Server

This guide explains which Firebase values belong in the backend environment, how to obtain an end-user Firebase ID token for protected HTTP endpoints, and how the separate MCP server uses Firebase credentials. The project has two separate trust paths:

1. **Gin HTTP API:** verifies an end-user Firebase ID token sent as `Authorization: Bearer <token>` and enforces profile roles.
2. **MCP stdio server:** uses Firebase Admin SDK credentials directly to access Firestore/Auth. It does not accept an OAuth token per tool call. Mutations are off by default and require a configured active admin operator UID.

A Google OAuth access token, Firebase Web API key, Firebase ID token, and Firebase Admin service-account credentials are different values. Do not substitute one for another.

## 1. Firebase project and web-app configuration

In Firebase Console, select the project used by this backend and record its **Project ID**. The backend uses it as `AAPTHA_PROJECT_ID`.

For frontend sign-in, register a Firebase Web app in that same project and use its client configuration (typically `apiKey`, `authDomain`, `projectId`, `appId`, and optionally `messagingSenderId`). The Firebase Web API key is a project identifier for Firebase client REST/SDK requests; it is not a user credential and does not authenticate API calls by itself. Keep the client configuration in the frontend's environment, not in the Gin or MCP server configuration.

Enable the providers that the frontend will offer under Firebase Authentication:

- **Email/Password** for `signInWithEmailAndPassword`.
- **Google** for Firebase's Google provider flow. Add the frontend's local and deployed hostnames to Firebase Authentication's authorized domains where required.

Firebase may require provider-specific OAuth configuration in the Firebase/Google Cloud project. That configuration belongs to the Firebase client/provider setup. This backend's Gin and MCP processes do not need a standalone Google OAuth client ID or client secret.

## 2. Firebase Admin SDK credentials for server processes

Both server processes use Firebase Admin SDK clients. In the local profile, Auth and Firestore calls are routed to the Docker emulators using `FIREBASE_AUTH_EMULATOR_HOST` and `FIRESTORE_EMULATOR_HOST`; no cloud service-account key is needed for those emulator calls. The production profile clears both emulator variables and connects to the cloud project selected by `AAPTHA_PROJECT_ID`. Both require standard PostgreSQL for profiles; Gin additionally needs TimescaleDB for location replicas. See [`postgres-timescale.md`](./postgres-timescale.md) for storage setup.

### Production in Google Cloud: Application Default Credentials / workload identity

Grant the production service identity only the required Firestore, Firebase Authentication user-management, and (when enabled) Firebase Remote Config permissions. Configure workload identity or Application Default Credentials; no service-account JSON key is needed.

### Local development: Firebase Emulator Suite

The local profile points the Admin SDK to the Docker emulator ports. It uses the project ID from `.env.local`, matching `FB_PROJECT_ID` in the emulator Compose service, and does not require cloud credentials. The Auth and Firestore emulator endpoints are `FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099` and `FIRESTORE_EMULATOR_HOST=127.0.0.1:8080`; keep these values in `.env.local`. Local Remote Config is forced off because the Firebase Emulator Suite does not emulate Remote Config.

For production running outside Google Cloud, store a service-account JSON outside source control and set `AAPTHA_CREDENTIALS_FILE` or `GOOGLE_APPLICATION_CREDENTIALS` in the deployment environment. Never put the JSON or private key in either environment file, chat, documentation, or source files.

`.env.local` and `.env.prod` are ignored by Git and are the only runtime environment files. Edit the appropriate file directly; never put service-account JSON or private keys in either file. Keep permissions restrictive and rotate any key that is exposed.

### Required Firebase access

For the production cloud profile, the service identity needs access appropriate to the enabled operations. Local emulator use does not require Firebase IAM permissions or a cloud service-account key:

- Firestore reads/writes for minimal user identity and access documents used by the HTTP API and MCP user tools; PostgreSQL stores full user profiles and location data does not use Firestore.
- Firebase Authentication token verification and user enable/disable operations for the HTTP employee activation/deactivation routes and MCP tools.
- Permission to read the Remote Config server template when `AAPTHA_REMOTE_CONFIG_ENABLED=true`.
- Standard PostgreSQL and TimescaleDB connection settings are separate from Firebase credentials. Configure `AAPTHA_DATABASE_URL` / `AAPTHA_POSTGRES_*` for standard PostgreSQL, and `AAPTHA_TIMESCALE_DATABASE_URL` / `POSTGRES_*` for TimescaleDB; Firebase IAM does not grant database access.

The MCP server explicitly skips Remote Config initialization because its tools operate on user profiles only.

## 3. Configure local and production profiles

Edit the existing `.env.local` for emulator development or `.env.prod` for the cloud profile. These are the only profile files; select one with `AAPTHA_ENV` when starting the process.

For local development, keep the Auth and Firestore emulator host values in `.env.local`, start the Firebase emulator if needed, then launch Gin with the local profile:

```sh
docker compose --env-file .env.local -f docker/firebase/compose.yaml up -d
AAPTHA_ENV=local go run .
```

For production, configure `.env.prod` with the cloud Firebase project ID, allowed UI origins, and database URLs. Provide credentials through workload identity/ADC or the deployment environment, then launch with:

```sh
AAPTHA_ENV=prod go run .
```

The MCP profile is selected the same way: `AAPTHA_ENV=local go run ./cmd/mcp-server` or `AAPTHA_ENV=prod go run ./cmd/mcp-server`. The MCP process uses Firebase Auth/Firestore and standard PostgreSQL; it does not connect to TimescaleDB.

`AAPTHA_ADDRESS` defaults to `:7070` and is set in both profile templates. `.env.local` has emulator-only endpoints and no cloud service-account key. `.env.prod` targets the cloud project; configure its allowed UI origins and production database URLs before use. In Google Cloud, prefer workload identity/ADC over a downloaded key.

For local MCP read-only operation, the default is sufficient:

```dotenv
AAPTHA_MCP_ALLOW_MUTATIONS=false
AAPTHA_MCP_OPERATOR_UID=
```

To register MCP mutation tools, opt in and set the Firebase Auth UID of an approved active admin profile:

```dotenv
AAPTHA_MCP_ALLOW_MUTATIONS=true
AAPTHA_MCP_OPERATOR_UID=the-admin-firebase-uid
```

This UID is not an OAuth token or password. It is used as the MCP operator policy identity and for self-demotion/self-deactivation protection. The MCP process still relies on the local MCP host/process boundary; do not expose it to an untrusted client. Read the dedicated [MCP server guide](./mcp-server.md) before enabling mutations.

## 4. Get the Firebase ID token for Gin API requests

### Preferred: use the Firebase client SDK in the frontend

The browser signs the user in with one of the Firebase Auth providers. Then obtain a Firebase **ID token** from the signed-in Firebase user. When the backend uses `AAPTHA_ENV=local`, configure the frontend Firebase client to use the same Auth/Firestore emulator ports from `.env.local`; the local backend expects emulator-issued tokens:

```ts
import { getAuth, signInWithEmailAndPassword } from "firebase/auth"

const auth = getAuth(firebaseApp)
const credential = await signInWithEmailAndPassword(auth, email, password)
const firebaseIDToken = await credential.user.getIdToken()
```

For Google sign-in, use Firebase Auth's Google provider instead:

```ts
import { getAuth, GoogleAuthProvider, signInWithPopup } from "firebase/auth"

const auth = getAuth(firebaseApp)
const result = await signInWithPopup(auth, new GoogleAuthProvider())
const firebaseIDToken = await result.user.getIdToken()
```

Send that Firebase ID token to the Gin API:

```ts
const response = await fetch("http://localhost:7070/api/v1/auth/me", {
  headers: { Authorization: `Bearer ${firebaseIDToken}` },
})
```

`getIdToken()` refreshes the short-lived ID token through Firebase Auth when necessary. Do not hard-code it, save it in `.env.local` or `.env.prod`, or log it. In production, use the deployed API origin and an HTTPS connection.

For Google sign-in, the browser should use Firebase Auth's `GoogleAuthProvider` flow. The API expects the resulting **Firebase ID token**, not Google's OAuth access token. A Google OAuth access token alone will receive `401` from the Gin API.

### Local cURL testing

For a one-off local test, obtain a short-lived ID token from a trusted Firebase client sign-in session, then place it in a shell variable without adding the literal token to shell history:

```sh
read -s FIREBASE_ID_TOKEN
export FIREBASE_ID_TOKEN
```

Call an authenticated endpoint:

```sh
curl --include \
  --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  http://localhost:7070/api/v1/auth/me
```

Do not commit the token or put a real token in scripts or documentation. If you use the Firebase Auth REST API for a local email/password test, it returns `idToken` and `refreshToken`; protect the password and both tokens, and avoid placing credentials directly in shell command history. The Firebase Web API key used in that REST request is not a replacement for the user's email/password or the returned ID token.

## 5. Gin API authentication and authorization

Run the API from the project root with the selected profile:

```sh
# Local Auth/Firestore emulators
AAPTHA_ENV=local go run .

# Production Firebase project (provide prod URLs and credentials)
AAPTHA_ENV=prod go run .
```

Build the Gin binary and run it with the desired profile:

```sh
mkdir -p bin
go build -o bin/aaptha-admin-api .
AAPTHA_ENV=local ./bin/aaptha-admin-api
# Or production/cloud:
AAPTHA_ENV=prod ./bin/aaptha-admin-api
```

The local profile uses emulator endpoints from `.env.local`; the production profile clears emulator environment variables and uses cloud Firebase.

```sh
curl --include http://localhost:7070/healthz
```

`/healthz` does not require Firebase credentials and does not verify Firestore, PostgreSQL, or TimescaleDB connectivity.

All `/api/v1` routes require a valid Firebase ID token in the Bearer header while `AAPTHA_AUTH_ENABLED=true`. If `AAPTHA_CHECK_TOKEN_REVOKED=true`, the middleware also checks revocation. Role authorization combines Firebase custom claims and role assignments in the minimal Firestore `users/{emailId}` access document; full profile and account/employment state are loaded from PostgreSQL:

- User reads: approved active `admin` or `hr`.
- Location reads: approved active `admin` or `hr`; records are read from primary PostgreSQL.
- User and location writes, role changes, CSV upload, employee activation/deactivation: approved active `admin`; user profile CRUD is PostgreSQL-primary, with only identity/access fields synchronized to Firestore, while location records are written to PostgreSQL and mirrored to TimescaleDB.
- Remote Config read: any authenticated account.

Profiles marked `pending`, `rejected`, or `deactivated` are denied. Setting `AAPTHA_AUTH_ENABLED=false` bypasses HTTP token and role checks and must be limited to isolated local development.

Example authenticated user read:

```sh
curl --include \
  --header "Authorization: Bearer ${FIREBASE_ID_TOKEN}" \
  http://localhost:7070/api/v1/users
```

The full route list, payloads, and cURL examples are in [`openapi.json`](./openapi.json).

## 6. Run the MCP user-tools server

The MCP server is a separate stdio process; it is not an HTTP endpoint and does not use `FIREBASE_ID_TOKEN` for each tool call. Select the desired Firebase profile when launching it through your MCP host:

```sh
AAPTHA_ENV=local go run ./cmd/mcp-server
AAPTHA_ENV=prod go run ./cmd/mcp-server
```

To run the compiled MCP server, build it and configure the MCP host to execute the binary from the project root with `AAPTHA_ENV=local` or `AAPTHA_ENV=prod` in its environment:

```sh
mkdir -p bin
go build -o bin/aaptha-admin-mcp ./cmd/mcp-server
AAPTHA_ENV=local ./bin/aaptha-admin-mcp
# Or production/cloud:
AAPTHA_ENV=prod ./bin/aaptha-admin-mcp
```

The process waits for MCP protocol messages on stdin/stdout and is normally launched by a trusted MCP host, not typed as an interactive command. Set `cwd` to the backend root and select the profile using `AAPTHA_ENV`; config loads `.env.local` or `.env.prod` accordingly. See [`mcp-server.md`](./mcp-server.md) for the complete host configuration example.

It reads the same Firebase Admin credentials and Firestore project as Gin. Its available read tools are `users_list`, `user_get_by_email`, and `user_get_by_employee_id`. When `AAPTHA_MCP_ALLOW_MUTATIONS=true` and the configured operator UID resolves to an approved active admin profile, it also registers user create/update/delete, role updates, activation/deactivation, and CSV bulk-upload tools.

The MCP server uses Firestore for minimal access metadata, Firebase Auth Admin SDK, and PostgreSQL for full profiles. `AAPTHA_AUTH_ENABLED` secures only the Gin API; it does not add per-caller authentication to an MCP stdio process. Restrict which local MCP hosts can launch the process, protect the service-account credentials, and leave mutations disabled unless necessary. Tool schemas, argument details, confirmation flags, examples, and operational safeguards are documented in [`mcp-server.md`](./mcp-server.md).

## Troubleshooting

| Symptom | Likely cause | Check |
| --- | --- | --- |
| Gin returns `401` | Missing, expired, malformed, or non-Firebase Bearer token | Acquire a current Firebase ID token from the signed-in Firebase user and send it in `Authorization: Bearer ...`. |
| Gin returns `403` | The profile is pending/rejected/deactivated or lacks the required role | Check profile account/employment state in PostgreSQL and assigned `role`/`roles` in the Firestore access document. |
| Firebase Admin initialization fails | Wrong profile/project, unreachable emulator, or missing production credentials | Confirm `AAPTHA_ENV` and `AAPTHA_PROJECT_ID`; for local, verify both emulator hosts and ports; for prod, verify workload identity/ADC or protected credentials. |
| MCP write tools are missing | MCP mutations are disabled | Set `AAPTHA_MCP_ALLOW_MUTATIONS=true`, configure an approved admin `AAPTHA_MCP_OPERATOR_UID`, and restart the MCP process. |
| MCP startup rejects the operator | Configured UID does not resolve to an active approved admin profile | Confirm the UID in Firebase Authentication, its PostgreSQL profile/status, and its Firestore `admin` role assignment. |
| MCP host cannot find tools | It launched the wrong directory/command or is not using stdio | Set `cwd` to the backend project root, set `AAPTHA_ENV=local` or `AAPTHA_ENV=prod` in the host process, and use either `go run ./cmd/mcp-server` or the absolute path to `bin/aaptha-admin-mcp`. |
| Firestore reads work but Remote Config fails | Missing Remote Config permission or disabled template | Check `AAPTHA_REMOTE_CONFIG_ENABLED` and the service identity's Remote Config access. |
