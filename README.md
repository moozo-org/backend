# backend

Moozo API — a Go HTTP service whose handlers are generated from an OpenAPI
spec, backed by MongoDB.

## Stack

| | |
|---|---|
| Language | Go 1.27 (module `moozo`) |
| HTTP server | [ogen](https://github.com/ogen-go/ogen), generated from OpenAPI 3.1 |
| Spec bundler | [redocly](https://redocly.com/docs/cli) (Node, pinned in `package.json`) |
| Database | MongoDB |

## Quick start

```sh
docker compose up --build
```

Brings up the API on `:8080` and MongoDB on `:27017`.

| Endpoint | Description |
|---|---|
| `POST /auth/register` | Create a pending `organizer` or `provider` account and email it a code; 202 even if the email is taken |
| `POST /auth/verify` | Activate a pending account with its six-digit code |
| `POST /auth/resend-verification` | Email a new code to a pending account |
| `POST /auth/login` | Exchange email and password for a session token (active accounts only) |
| `POST /auth/logout` | Revoke the current session (`Authorization: Bearer <token>`) |
| `POST /auth/forgot-password` | Email a password reset code |
| `POST /auth/reset-password` | Set a new password with that code; logs out every session |
| `POST /auth/change-password` | Change the password (current + new); revokes the user's other sessions |
| `GET /docs` | Swagger UI |
| `GET /docs/openapi.yaml` | The OpenAPI spec the server was generated from |

## Layout

```
cmd/
  main.go            entrypoint; mounts the ogen server and the docs routes
  Dockerfile         multi-stage build (generates the spec, then compiles)
  seed/              creates test users for every role in a local database
internal/api/
  handler.go         hand-written handlers implementing the ogen interface
  doc.go             Swagger UI and spec-serving handlers (outside ogen)
  middleware/        ogen request logging and shared log helpers
  openapi/
    server.yaml      public OpenAPI spec — the source of truth
    admin_server.yaml admin API spec (/admin routes), not generated yet
    internal_server.yaml webhooks between services, never routed publicly
    redocly.yaml     declares the three APIs and their lint rules
    paths/           one file per path, $ref'd from server.yaml
    components/      shared schemas and responses, one file each
    generate.go      //go:generate directives (bundle + codegen)
    bundled/         generated: the flattened spec
    generated/       generated: the ogen server
moozo/               domain types: User, Session, VerificationCode, their
                     repositories, and the Mailer interface
  moozotest/         in-memory repository and mailer fakes for tests above them
internal/app/        application layer (CQRS): the HTTP handler calls a
  command/           command (changes state) or a query (reads state), which
  query/             holds the use case's logic and calls the repositories
internal/mail/       Mailer implementations: the app's emails sent through
                     pkg/brevo, and a logger for development
internal/mongodb/     MongoDB repositories
  schemas/           one JSON validator + indexes file per collection
pkg/brevo/           app-agnostic Brevo API client (email; SMS later)
```

`bundled/` and `generated/` are git-ignored and rebuilt from `openapi/server.yaml`.

## Code generation

Adding or changing an endpoint means editing `internal/api/openapi/server.yaml`, then:

```sh
npm ci             # once, installs the pinned redocly
go generate ./...
```

The admin API is meant for an internal-only app, with no login: each admin
account is seeded with its own token, sent as `X-Admin-Token` (`adminToken` in
the spec). Neither the admin server nor the token seeding is built yet.

`server.yaml`, `admin_server.yaml` and `internal_server.yaml` share `paths/` and
`components/`; each path file is referenced by exactly one of them. Only
`server.yaml` is bundled and generated today.

Lint all three before pushing (CI does too):

```sh
cd internal/api/openapi && npx --no-install redocly lint
```

`go generate` bundles the spec into `internal/api/openapi/bundled` and regenerates
the ogen server from it. Implement any new operation on `Handler` in
`handler.go` — the build fails until every operation in the spec has a method,
which is the intended feedback loop.

A global `npm i -g @redocly/cli` works too; `npx --no-install` finds it on
`PATH`. Either way the version must match `package.json`, and `npm ci` is what
guarantees that in Docker and CI.

### Docs endpoints

`/docs` and `/docs/openapi.yaml` are deliberately **not** in the OpenAPI spec.
They're plain `net/http` handlers mounted on a `ServeMux` in `main.go`, ahead of
the ogen server. They serve static content, so codegen bought nothing, and
keeping them out means the published spec describes only real API surface.

They are registered only when `PRODUCTION` is false, so in production the
routes cease to exist rather than returning 404 from a registered path.

## Configuration

Loaded from the environment at startup (`internal/config`), all names uppercase.
See `.env.example`.

| Variable | Default | Notes |
|---|---|---|
| `PORT` | `8080` | |
| `PRODUCTION` | `false` | When true, `/docs` and `/docs/openapi.yaml` are not registered |
| `MONGODB_URI` | `mongodb://localhost:27017` | No auth — local development only |
| `MONGODB_DATABASE` | `moozo` | |
| `BREVO_API_KEY` | | Brevo API key for transactional email. Unset: verification codes are logged instead. Required when `PRODUCTION` is true |
| `MAIL_FROM_EMAIL` | | Sender address; must be verified in Brevo. Required with `BREVO_API_KEY` |
| `MAIL_FROM_NAME` | `Moozo` | Sender name |
| `TRUSTED_PROXIES` | `0` | Reverse proxies that append to `X-Forwarded-For`; see [Rate limits](#rate-limits) |

The server connects and pings MongoDB at startup and refuses to start if it
can't.

## Users

Accounts live in the `users` collection, whose schema is
`internal/mongodb/schemas/users.json`: a `$jsonSchema` validator (strict, rejects
unknown fields) and a case-insensitive unique index on `email` (collation
strength 2).

Every `*.json` in that directory is embedded in the binary and describes the
collection it is named after. `mongodb.NewRepository` applies them all at
startup: it creates missing collections, re-applies validators to existing
ones with `collMod`, and rebuilds an index whose options changed, so schema
edits roll out on deploy. Indexes removed from a file are not dropped — that
needs a manual `dropIndex`.

`moozo.User` has no storage tags; `internal/mongodb` maps it to a private
`userDocument`. Tests catch the copies drifting apart:
`internal/mongodb/schema_test.go` (each schema file vs its document type, and
the role and status enums vs `moozo.Roles` / `moozo.Statuses`) and
`TestSpecEnumsMatchDomain` in `internal/api` (the spec's enums vs the domain's).

| Field | Type | |
|---|---|---|
| `_id` | binData (UUID v7, subtype 4) | time-ordered, generated by the register command |
| `email` | string | normalized by `moozo.NormalizeEmail`, unique ignoring case |
| `password_hash` | string | bcrypt; never returned by the API |
| `role` | `organizer` \| `provider` \| `admin` | |
| `status` | `pending` \| `active` | see [Email verification](#email-verification) |
| `created_at`, `updated_at` | date | |

`POST /auth/register` only accepts `organizer` and `provider`: the spec's
`RegisterRole` enum leaves out `admin`, so ogen rejects it with a 400 before the
handler runs, and the register command checks again against `moozo.SelfServiceRoles`.
Admins must be created some other way — locally, `go run ./cmd/seed` (see
[Seeding test users](#seeding-test-users)).

### One account per mailbox

Every email is stored and looked up in the one spelling `moozo.NormalizeEmail`
returns, so the same mailbox cannot hold two accounts. The spec's email format
is loose (it accepts `"jane"@example.com`), and a domain has several
equivalent forms (`example.com.`, `exämple.com` vs `xn--exmple-cua.com`). The
local part is lowercased and NFC-normalized, quoted local parts and invisible
characters are rejected with a 400, and the domain goes through IDNA and loses
its trailing dot. Lookups (login, verify, reset...) treat an email it rejects
as unknown. Provider aliases (`jane+tag@`, Gmail's `j.ane@`) are kept as
distinct addresses.

### Sign-up does not reveal accounts

`POST /auth/register` answers 202 for every valid request, whether or not the
email is taken; only the email sent differs:

- a new address gets a `pending` account and a verification code;
- a pending account gets a new code (at most one a minute, like resend);
- an active account gets a notice that someone tried to sign up with it (at
  most one a minute, counted in `rate_limits`).

Both paths hash the password, so timing does not tell them apart either. If
the email cannot be sent, the answer is still 202 and the failure is logged.

## Email verification

`POST /auth/register` creates the account as `pending` and emails it a
six-digit code. A pending account cannot log in: the right password gets a 403
(a wrong one still gets the usual 401, so the status is not revealed).
`POST /auth/verify` with the email and code makes it `active`.

- A code is valid for 15 minutes (`command.VerificationCodeLifetime`) and for
  5 attempts (`command.MaxVerificationAttempts`); after either it is deleted
  and the user must ask for a new one. Each attempt is counted atomically
  before the comparison, so parallel guesses cannot exceed the limit.
- Codes live in the `verification_codes` collection, keyed by user ID, so a
  user has at most one: sending a new code replaces the old. Only the code's
  SHA-256 is stored, and a TTL index on `expires_at` cleans up expired ones.
- `POST /auth/resend-verification` always answers 202, whether the email is
  unknown, already active or pending, and sends at most one code a minute
  (`command.ResendCooldown`).
- A wrong code, an expired one and an unknown email all get the same 400.
  Verifying an already active account succeeds, so a retried request is
  harmless.
- If the email cannot be sent at sign-up, the account is still created
  (202) and the failure is logged; the user can resend.
- Seeded accounts are created `active`.

Emails go through [Brevo](https://developers.brevo.com)'s transactional API,
chosen because it also does SMS. `pkg/brevo` is a generic client for its API;
`internal/mail` writes the application's emails and sends them with it. Without `BREVO_API_KEY`
the server logs each code instead — look for `verification code` or
`password reset code` in the API logs. Production refuses to start without a key.

> Users created before verification existed have no `status` and cannot log
> in. Drop the local database (`docker compose down -v`, or `db.dropDatabase()`
> in `mongosh`) and rerun the seed.

## Password reset

`POST /auth/forgot-password` emails a six-digit code;
`POST /auth/reset-password` with the email, the code and a new password sets
it. It works like [email verification](#email-verification), with these
differences:

- A code is valid for 30 minutes (`command.PasswordResetCodeLifetime`), and
  still for 5 attempts and one email a minute.
- Codes live in their own `password_reset_codes` collection, so asking for a
  reset does not replace a pending user's verification code.
- A code works once: it is deleted before the password changes, and of two
  concurrent resets with it only the one that deleted it goes on.
- The new password follows the sign-up rules (8 to 72 bytes). It is checked
  before the code, so an invalid one does not spend an attempt.
- A reset deletes every session of the user, through the `user_id` index on
  `sessions`, and activates a pending account, since the code proves the user
  owns the email.
- forgot-password always answers 202, and a wrong, expired or used code or an
  unknown email all get the same 400, so neither reveals which emails have
  accounts.

## Rate limits

`api.RateLimit` answers 429, with `Retry-After`, once a client exceeds the limit
of an operation in `api.RateLimits` (for example 20 logins per 15 minutes).
Every operation whose spec documents a 429 is in that table, and only those
(`TestRateLimitsMatchSpec`). Counters are fixed windows in the `rate_limits`
collection, so the limits hold across API instances, and a TTL index deletes
them when their window ends. IPv6 clients are grouped by /64.

These cap the volume one client can send. Brute force against one code is
stopped by the 5-attempt limit, and inbox flooding by the one-email-a-minute
cooldowns.

Behind reverse proxies, set `TRUSTED_PROXIES` to how many of them append to
`X-Forwarded-For`; otherwise every client shares the proxy's address and they
hit the limits together. The header is never trusted beyond that many hops,
since clients can write it.

## Sessions

`POST /auth/login` returns an opaque, random 256-bit token, valid for seven
days (`command.SessionLifetime`). Clients send it as
`Authorization: Bearer <token>` on operations that declare `bearerAuth` in the
spec; ogen calls `Handler.HandleBearerAuth`, which runs the `Authenticate`
query and puts the `moozo.Session` in the request context.

- Only the token's SHA-256 is stored, as the `_id` of the `sessions`
  collection, so a database leak does not hand out working tokens.
- `POST /auth/logout` deletes the session: revocation is immediate.
- `POST /auth/change-password` needs the current password too, so a stolen
  token alone cannot take over the account. It then deletes every other
  session of the user (through the `user_id` index on `sessions`) and keeps
  the caller's. A wrong current password is a 403, not a 401, so clients do
  not mistake it for an expired session.
- The session stores the user's role at login, so authorization needs no user
  lookup. Anything that changes a user's role must also delete their
  sessions, or the old role lasts until they expire.
- A TTL index on `expires_at` lets MongoDB delete expired sessions; it runs
  about once a minute, so `Authenticate` also checks the expiry itself.
- A wrong password and an unknown email get the same 401, and both cost one
  bcrypt comparison, so neither the response nor its timing reveals which
  emails have accounts.
- An operation restricts itself to some roles by listing them on its security
  requirement; `HandleBearerAuth` answers any other role with 403. Leaving
  the list empty, as `logout` does, admits every logged-in user. Admins are
  not let in implicitly: list `admin` where they need access.

  ```yaml
  security:
    - bearerAuth: [organizer, admin]
  responses:
    '403':
      $ref: ../components/responses/Forbidden.yaml
  ```

  `TestSpecSecurityRolesAreDomainRoles` fails on a role missing from
  `moozo.Roles`, since a typo would lock everyone out.
- ogen answers every security-handler error with 401; `statusCode` keeps 401
  only for a missing or invalid token, gives 403 for a role the operation does
  not allow, and makes anything else, such as a database outage during
  authentication, a 500. These errors bypass `LoggingMiddleware`, so
  `Handler.NewError` logs them.

Event guests have no account. The spec gives them a separate `guestAuth` scheme
(`X-Guest-Token`, from `POST /events/{event_id}/guests/session`), accepted
alongside `bearerAuth` on the routes guests use. Guest sessions are not built
yet, so `Handler.HandleGuestAuth` rejects every guest token.

### Errors

Every error body is `{"code": ..., "error_message": ...}`. Clients switch on
`code` (the `ErrorCode` enum), never on the message. A handler sets a specific
code where the spec documents one (`email_taken`, `invalid_credentials`, ...);
anything else gets the generic code of its status from `errorCode`.

### Local overrides

`compose.override.yaml` is git-ignored and merged over `compose.yaml`
automatically — no `-f` flags. Put machine-specific tweaks there rather than
editing `compose.yaml`.

> **Linux kernel ≥ 6.19:** MongoDB 8 refuses to start
> ([SERVER-121912](https://jira.mongodb.org/browse/SERVER-121912)), and
> `mongo:latest` is 8.x. Symptom is a healthcheck that never passes and
> `dependency failed to start: container moozo-mongo is unhealthy`. Work around
> it with an override until it's fixed upstream:
>
> ```yaml
> services:
>   mongo:
>     image: mongo:7
> ```

## CI

`.github/workflows/ci.yml` runs on pull requests and pushes to `main`:

- **lint** — golangci-lint, max cyclomatic complexity **12**, generated code excluded
- **test** — `go build`, `go test -race`, and coverage (gated on lint passing),
  with a `mongo:7` service container for the MongoDB integration tests

Coverage excludes `internal/api/openapi/generated`; including ogen's output drags the
number to near zero regardless of how well the hand-written code is tested. The
profile and an HTML report are uploaded as a build artifact.

Both jobs share `.github/actions/generate`, a composite action that installs
redocly and runs `go generate` — the checked-out tree doesn't compile until it
has, since the generated code isn't committed.

## Local development

```sh
npm ci                    # pinned redocly
go generate ./...         # bundle spec + generate server
go build ./...
go test ./...
docker compose up --build # full stack
```

The repository and schema tests in `internal/mongodb` need a real MongoDB. They
skip unless `MONGODB_TEST_URI` is set (and fail instead when `CI` is set). Each
test creates and drops its own `test_<id>` database, so any server will do,
including the compose one:

```sh
docker compose up -d mongo
MONGODB_TEST_URI=mongodb://localhost:27017 go test ./...
```

### Seeding test users

`cmd/seed` creates three accounts per role, admins included, through
`command.CreateUser` (the role-unrestricted core of `RegisterUser`). It reads
`MONGODB_URI` and `MONGODB_DATABASE` like the server, refuses to run when
`PRODUCTION=true`, and skips accounts that already exist, so it is safe to
rerun:

```sh
docker compose up -d mongo
go run ./cmd/seed
```

Every seeded account has the password **`password123`** — local testing only.

| Role | Emails |
|---|---|
| `organizer` | `organizer1@moozo.test`, `organizer2@moozo.test`, `organizer3@moozo.test` |
| `provider` | `provider1@moozo.test`, `provider2@moozo.test`, `provider3@moozo.test` |
| `admin` | `admin1@moozo.test`, `admin2@moozo.test`, `admin3@moozo.test` |

```sh
curl -s localhost:8080/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"admin1@moozo.test","password":"password123"}'
```

Linting locally, matching CI:

```sh
docker run --rm -v "$PWD":/app -w /app \
  golangci/golangci-lint:v2.13.2 golangci-lint run
```
