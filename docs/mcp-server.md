# Aaptha Admin MCP Server

This document describes the separate Model Context Protocol (MCP) process that exposes employee-profile operations. It uses [`github.com/mark3labs/mcp-go`](https://github.com/mark3labs/mcp-go) and communicates over MCP **stdio**. It shares the selected Firebase project/profile with the Gin backend: local profile uses Auth/Firestore emulators, while production connects to cloud Firebase. PostgreSQL is the source of truth for full user profiles; Firestore `users/{emailId}` retains only identity/access metadata and assigned roles. Existing full Firestore profiles are imported idempotently to PostgreSQL and compacted before MCP starts, and later imports never overwrite existing PostgreSQL profile details. MCP does not expose location tools and does not connect to TimescaleDB. For Compose, Goose migrations, and storage behavior, see [`postgres-timescale.md`](./postgres-timescale.md). For Firebase project setup and profile commands, see [`firebase-setup.md`](./firebase-setup.md).

## Two independent server processes

Run the HTTP API from the backend project root with the selected profile:

```sh
AAPTHA_ENV=local go run .
AAPTHA_ENV=prod go run .
```

`AAPTHA_ENV=local` loads `.env.local` and routes Auth/Firestore to the local emulators. `AAPTHA_ENV=prod` loads `.env.prod`, clears emulator endpoints, and uses the Firebase cloud project.

The MCP process is normally launched and supervised by an MCP host/client. Use one of these profile-specific commands:

```sh
AAPTHA_ENV=local go run ./cmd/mcp-server
AAPTHA_ENV=prod go run ./cmd/mcp-server
```

The MCP process speaks JSON-RPC over stdin/stdout and stays running while its host keeps the stdio session open. Do not redirect protocol stdout to a log file or insert terminal output into the MCP stream; process logs are written to stderr. The MCP process does not listen on an HTTP port and does not replace or start the Gin server. Both processes can run at the same time and access the same Firebase project.

To build separate binaries:

```sh
mkdir -p bin
go build -o bin/aaptha-admin-api .
go build -o bin/aaptha-admin-mcp ./cmd/mcp-server
```

Run the Gin executable from the project root with the desired profile:

```sh
AAPTHA_ENV=local ./bin/aaptha-admin-api
AAPTHA_ENV=prod ./bin/aaptha-admin-api
```

For the MCP host, set the binary path as `command`, `args` to an empty array, `cwd` to the backend root, and include `AAPTHA_ENV=local` or `AAPTHA_ENV=prod` in the host's process environment. A manual `./bin/aaptha-admin-mcp` launch waits for MCP stdio messages and is not an interactive command prompt.

## Configuration and startup requirements

Run from the backend root and set `AAPTHA_ENV=local` or `AAPTHA_ENV=prod`; config loads `.env.local` or `.env.prod` respectively. Local MCP calls Auth/Firestore emulators and needs no cloud credentials. Production clears emulator endpoints and uses the cloud project with workload identity/ADC or an explicitly configured service-account path. Both profiles need standard PostgreSQL and its `sql/postgres/` migrations.

For a local MCP host, set `AAPTHA_ENV=local`; for production, set `AAPTHA_ENV=prod`. The selected profile file supplies the Firebase project and emulator/cloud settings. Only production outside Google Cloud needs a protected service-account path or `GOOGLE_APPLICATION_CREDENTIALS`.

Keep service-account JSON and private keys outside source control. The MCP process and Gin API require standard PostgreSQL for profiles. The Gin API also requires TimescaleDB for location replicas and aggregates; MCP does not use that database. Apply all `sql/postgres/` migrations, including `00004_user_roles_in_firestore.sql`, before starting MCP, and apply both `sql/postgres/` and `sql/timescale/` migration sets before starting Gin. At startup, both processes import legacy full Firestore user documents using insert-only PostgreSQL writes and reduce them to identity/access metadata only after a PostgreSQL profile row is available. Existing PostgreSQL details are never overwritten from Firestore. See [`postgres-timescale.md`](./postgres-timescale.md) for the exact commands and migration safeguards.

The MCP server does not use the former CLI OAuth settings, Firebase Web API key, or bearer tokens.

The following MCP settings are available in `.env.local` and `.env.prod`:

| Setting | Default | Purpose |
| --- | --- | --- |
| `AAPTHA_MCP_ALLOW_MUTATIONS` | `false` | Registers write-capable MCP tools only when explicitly enabled. Read tools are always registered. |
| `AAPTHA_MCP_OPERATOR_UID` | empty | Firebase UID of the approved admin profile used to authorize each MCP mutation and protect against self-demotion/self-deactivation. Required when mutations are enabled. |
| `AAPTHA_MAX_CSV_BYTES` | `10485760` | Maximum CSV input size for bulk upload. |
| `AAPTHA_MAX_CSV_ROWS` | `5000` | Maximum CSV data rows for bulk upload. |
| `AAPTHA_ENV` | `local` | Selects `.env.local` or `.env.prod`; production clears Firebase emulator endpoints. |
| `AAPTHA_PROJECT_ID` | `aaptha-mob-app` | Firebase project used by the Admin SDK. |
| `FIRESTORE_EMULATOR_HOST` | `127.0.0.1:8080` locally | Required for local profile; production unsets it. |
| `FIREBASE_AUTH_EMULATOR_HOST` | `127.0.0.1:9099` locally | Required for local profile; production unsets it. |
| `AAPTHA_CREDENTIALS_FILE` | empty | Optional production service-account path; local emulator use needs no key. |
| `AAPTHA_DATABASE_URL` | empty | Standard PostgreSQL URL; local can build it from `AAPTHA_POSTGRES_*`, prod requires an explicit URL. |
| `AAPTHA_POSTGRES_DB` | `aaptha_admin` | Local standard PostgreSQL database name. |
| `AAPTHA_POSTGRES_USER` | `aaptha_admin` | Local standard PostgreSQL user. |
| `AAPTHA_POSTGRES_PASSWORD` | empty | Required to start the local standard PostgreSQL Compose service. |
| `AAPTHA_POSTGRES_HOST` | `localhost` | Host used to build the local PostgreSQL URL. |
| `AAPTHA_POSTGRES_PORT` | `5433` | Local standard PostgreSQL host port. |

### Read-only mode (default)

With `AAPTHA_MCP_ALLOW_MUTATIONS=false`, the MCP server registers only:

- `users_list`
- `user_get_by_email`
- `user_get_by_employee_id`

This is the recommended initial mode. These tools can still read sensitive profile information, so run the MCP process only for a trusted local MCP host.

### Enabling mutations

To register create/update/delete, role, activation, and bulk-upload tools, configure an operator UID and explicitly opt in:

```dotenv
AAPTHA_MCP_ALLOW_MUTATIONS=true
AAPTHA_MCP_OPERATOR_UID=the-uid-of-an-approved-admin-profile
```

At startup and before every mutation, the server reads the configured operator's PostgreSQL profile and hydrates assigned roles from the Firestore access document. It requires an active account with the `admin` role. The configured UID is also passed to existing service methods for self-demotion and self-deactivation checks. If the UID is missing, invalid, disabled, pending/rejected, deactivated, or lacks the `admin` role, startup or the requested operation fails.

This is an **operator policy check**, not per-request end-user authentication. The MCP server uses privileged Firebase Admin credentials directly. Stdio limits access to the local process connection, but any MCP host/user able to invoke that process can use its registered tools. Do not expose this process through an untrusted remote transport, share its credentials, or enable mutations for untrusted clients. `AAPTHA_AUTH_ENABLED` controls Gin API middleware; it does not secure the MCP process.

## MCP client configuration

Configure your MCP host to launch the process from the backend project root. The exact config location varies by MCP client; the transport settings are generally equivalent to:

```json
{
  "mcpServers": {
    "aaptha-admin-users": {
      "command": "/absolute/path/to/aaptha-admin-bk-app/bin/aaptha-admin-mcp",
      "args": [],
      "cwd": "/absolute/path/to/aaptha-admin-bk-app",
      "env": {
        "AAPTHA_ENV": "local",
        "AAPTHA_MCP_ALLOW_MUTATIONS": "false"
      }
    }
  }
}
```

Set `AAPTHA_ENV` to `local` for `.env.local` or `prod` for `.env.prod` in the host's environment. Set the project-root `cwd` so the selected profile file is loaded. Production should use workload identity/ADC or a protected credential file path supplied outside source control. To enable mutations, set `AAPTHA_MCP_ALLOW_MUTATIONS` to `true` and include the approved `AAPTHA_MCP_OPERATOR_UID`. For development without a prebuilt binary, use `"command": "go"`, `"args": ["run", "./cmd/mcp-server"]`, and keep `cwd` set to the project root.

A local manual launch is useful for startup diagnostics, but the process expects an MCP client to speak the stdio protocol. It is not a conventional interactive shell command and will remain open waiting for protocol messages.

## User tools

The MCP server operates through `internal/service.Users`, the same service used by the Gin API. Tool errors are returned as MCP tool errors. Not-found, conflict, and validation errors are reported directly; unexpected infrastructure errors are kept generic in the tool response and logged by operation name to stderr.

### Read tools

| Tool | Required arguments | Behavior |
| --- | --- | --- |
| `users_list` | none | Returns every profile. This may include phone numbers, address, and Aadhaar data. Avoid broad listing unless needed. |
| `user_get_by_email` | `emailId` | Returns one full profile by email ID. |
| `user_get_by_employee_id` | `employeeId` | Returns one profile by employee ID; duplicate IDs produce a conflict instead of an arbitrary match. |

Example invocation:

```json
{
  "name": "user_get_by_employee_id",
  "arguments": { "employeeId": "AAP-1001" }
}
```

The successful tool result is a JSON user-profile object. Treat returned profile content as personal information and do not paste it into untrusted prompts, external tools, or logs.

### Mutation tools (opt-in)

These tools are registered only when `AAPTHA_MCP_ALLOW_MUTATIONS=true` and an approved `AAPTHA_MCP_OPERATOR_UID` is configured.

| Tool | Arguments | Behavior and safeguards |
| --- | --- | --- |
| `user_create` | `emailId`, either `firstName` or `displayName`; optional `lastName`, `uid`, other name/contact/address/employee/Aadhaar fields | Creates a full profile in PostgreSQL and writes minimal identity/access metadata to Firestore. Role defaults to `employee`; account status defaults to `approved`. Single-name users are supported. Set access roles separately with `user_set_roles`. |
| `user_update` | `emailId`; any subset of editable profile fields | Applies a partial update and preserves omitted values. It does not change access roles or account status. |
| `user_delete` | `emailId`, `confirm` | Requires `confirm: true`; deletes the PostgreSQL profile and its minimal Firestore access document, not the Firebase Auth account. |
| `user_set_roles` | `emailId`, `roles`, `confirm` | Requires `confirm: true`; replaces the complete access-role set (`admin`, `hr`, `employee`) in Firestore and stores the comma-separated role string in PostgreSQL; can grant/revoke admin. |
| `employee_deactivate` | `employeeId`, `confirm` | Requires `confirm: true`; marks the profile deactivated and disables the Firebase Auth account. |
| `employee_activate` | `employeeId`, `confirm` | Requires `confirm: true`; only reactivates a profile deactivated by this flow, restoring its prior account status and enabling Firebase Auth. |
| `users_bulk_upload_csv` | `csv`, `confirm` | Requires `confirm: true`; runs the same CSV validation and upsert workflow as the HTTP bulk endpoint. CSV roles can change access, so use only trusted input. |

#### Create example

```json
{
  "name": "user_create",
  "arguments": {
    "emailId": "ravi.kumar@example.test",
    "firstName": "Ravi",
    "middleName": "",
    "lastName": "Kumar",
    "primaryPhone": "+91 98765 43210",
    "address": "Bengaluru, Karnataka",
    "employeeId": "AAP-1001"
  }
}
```

#### Partial update example

```json
{
  "name": "user_update",
  "arguments": {
    "emailId": "ravi.kumar@example.test",
    "primaryPhone": "+91 90000 00000",
    "address": "Bengaluru, Karnataka"
  }
}
```

Omitted update fields remain unchanged. Role and account-status fields are intentionally not accepted by `user_update`; use the dedicated role and employee-status tools.

#### Set roles example

```json
{
  "name": "user_set_roles",
  "arguments": {
    "emailId": "ravi.kumar@example.test",
    "roles": ["hr", "employee"],
    "confirm": true
  }
}
```

This replaces, rather than appends to, the current Firestore role assignments. The legacy `role` string and `roles` array are both kept in Firestore for access compatibility; PostgreSQL stores the same roles in `user_profiles.role` as a comma-separated string. Do not remove the configured operator's `admin` role; the service's self-admin protection rejects it.

#### Deactivate example

```json
{
  "name": "employee_deactivate",
  "arguments": {
    "employeeId": "AAP-1001",
    "confirm": true
  }
}
```

The operation is keyed by employee ID and rejects duplicate matches. Deactivation first blocks profile access, then disables Firebase Auth. If the two systems cannot be updated consistently, the tool returns a partial-update error; inspect the employee state before retrying.

#### Bulk upload example

```json
{
  "name": "users_bulk_upload_csv",
  "arguments": {
    "confirm": true,
    "csv": "emailId,firstName,lastName,employeeId,role,accountStatus\nravi.kumar@example.test,Ravi,Kumar,AAP-1001,employee,approved\n"
  }
}
```

Bulk import validates the complete CSV before writing; invalid rows fail the operation without saving profiles. The maximum byte size and row count are controlled by `AAPTHA_MAX_CSV_BYTES` and `AAPTHA_MAX_CSV_ROWS`.

## Operational notes

- The Gin API remains available separately at `http://localhost:7070` by default; its public `/healthz` endpoint is a liveness check. The MCP process uses stdio and does not use the Gin port.
- Both processes select `.env.local` or `.env.prod` through `AAPTHA_ENV` and use the same Firebase project/profile credentials. A change made through an MCP tool is visible to subsequent HTTP API reads and vice versa.
- The MCP server does not expose location tools in this initial version; it exposes user-profile operations only.
- Keep profile-read output and CSV data out of shell history and source control. Aadhaar values and contact/address fields are especially sensitive.
- `confirm: true` is a tool-level guard against accidental mutations, not a substitute for the MCP client's user-approval policy or process-level trust.
- Run `AAPTHA_ENV=local go run ./cmd/mcp-server` or `AAPTHA_ENV=prod go run ./cmd/mcp-server` through the MCP host rather than running the Gin server with the MCP transport. They are separate entrypoints.
