# User Account Storage on SQLite v1

- **Status:** Accepted Milestone 2 storage contract
- **Scope:** Initial server-local persistence for user identities and profiles
- **Related:** [User identity and registration core v1](../protocols/user-identity-v1.md), [ADR-004](../decisions/ADR-004-user-identity-and-account-model.md), [ADR-005](../decisions/ADR-005-sqlite-prototype-storage.md)

## 1. Purpose and boundaries

This document defines the first SQLite schema and storage behavior needed to implement local user registration, login lookup and profile updates. It is an adapter contract, not a network protocol. The domain/application layer owns identity validation, proof verification and account rules; the SQLite adapter owns durable records, constraints, migration and transaction behavior.

The Go implementation is `internal/adapters/storage/sqlite`, which uses the CGo-free `modernc.org/sqlite` `database/sql` driver. Versioned migration SQL is embedded from `internal/adapters/storage/sqlite/migrations/`; the adapter exports `Open`, `Close` and the `useraccount.Store` operations. The driver is BSD-3-Clause; it packages the public-domain SQLite engine plus additional third-party code and dependencies, which remain subject to their own notices.

The initial deployment has one Acord server process using one server-owned database file. Milestone 2 does not persist communities, messages, sessions, challenges, private keys, recovery phrases, passwords or avatar bytes. Registration/login challenge state is bounded and process-local as specified in the identity protocol; a process restart invalidates outstanding challenges.

## 2. Schema version 1

The database uses SQLite integer values for UTC Unix seconds, BLOB for raw key bytes and TEXT for UTF-8 strings. The adapter MUST enable foreign-key enforcement on every connection and set a finite busy timeout. It MUST NOT expose SQL types through domain or protocol APIs.

The migration history table is:

```sql
CREATE TABLE schema_migrations (
    version     INTEGER PRIMARY KEY,
    applied_at  INTEGER NOT NULL
);
```

Migration 1 creates the user table:

```sql
CREATE TABLE users (
    user_id             TEXT PRIMARY KEY,
    root_public_key     BLOB NOT NULL UNIQUE,
    username            TEXT NOT NULL COLLATE BINARY UNIQUE,
    display_name        TEXT,
    bio                 TEXT,
    avatar_ref          TEXT,
    registered_at      INTEGER NOT NULL,
    profile_updated_at  INTEGER NOT NULL,
    account_status      TEXT NOT NULL DEFAULT 'active'
                            CHECK (account_status IN ('active', 'disabled')),
    CHECK (typeof(user_id) = 'text'),
    CHECK (typeof(root_public_key) = 'blob' AND length(root_public_key) = 32),
    CHECK (typeof(username) = 'text'),
    CHECK (length(username) BETWEEN 3 AND 32),
    CHECK (username NOT GLOB '*[^a-z0-9_]*'),
    CHECK (display_name IS NULL OR
           (typeof(display_name) = 'text' AND
            length(CAST(display_name AS BLOB)) BETWEEN 1 AND 128)),
    CHECK (bio IS NULL OR
           (typeof(bio) = 'text' AND length(CAST(bio AS BLOB)) <= 1024)),
    CHECK (typeof(registered_at) = 'integer' AND registered_at >= 0),
    CHECK (typeof(profile_updated_at) = 'integer' AND profile_updated_at >= 0)
);
```

The adapter MUST additionally apply the canonical ID, UTF-8, display-name control-character and bio control-character validations from the identity protocol before writes. SQLite constraints are defense in depth and do not replace domain validation. `home_server_id` is not repeated in each row: the service supplies this server's configured identity when constructing account/profile results. Avatar bytes and upload metadata are outside this schema; `avatar_ref` is nullable and MUST remain null until the separately specified upload binding is implemented.

`user_id` is the primary key. `root_public_key` and `username` are independently unique. The username constraint is binary and case-sensitive, but the protocol's lowercase-only syntax means case variants are invalid at the application boundary. Timestamps are non-negative UTC Unix seconds; the adapter rejects negative values. `registered_at` never changes. `profile_updated_at` is set at registration and on a successful profile mutation becomes `max(current_utc_unix_seconds, previous_value + 1)`, so it advances monotonically despite second-level timestamp precision.

## 3. Migration behavior

Migration files are ordered, immutable once released and assigned positive integer versions. A migration runner MUST:

1. Open a transaction before applying each migration.
2. Apply versions in strictly increasing order without gaps from the empty schema.
3. Record the version and application timestamp in `schema_migrations` in the same transaction as the schema change.
4. Roll back the migration and version record together on failure.
5. Refuse to start if a database has an unknown newer version, duplicate/inconsistent migration record, or unsupported schema state.
6. Treat a version already recorded as applied; never apply its SQL a second time.

The first database starts with the migration history table and migration 1. The schema version itself is the greatest recorded migration version, or zero when no migration has run. The adapter exposes no partially migrated database to application services.

## 4. Required storage operations and atomicity

The application-facing storage boundary MUST support these semantic operations:

- Find an account by `user_id` or raw `root_public_key`.
- Find an account by exact username for local uniqueness checks.
- Insert a registered account.
- Read the public profile by `user_id`.
- Update the profile fields allowed by identity protocol v1.
- Set an account to `disabled` or back to `active` as an operator/application action.

Registration uses one database transaction. It inserts the account and all v1 profile fields together. A uniqueness conflict on user ID/key maps to `already_registered`; a username conflict maps to `username_unavailable`. The implementation MUST map constraint errors without exposing SQL text or internal database details. Any failure rolls back the complete account insert.

Profile update uses one transaction or one atomic SQL update. It first validates the complete proposed profile, then changes all supplied fields and `profile_updated_at` together. A username conflict or any other failure leaves every stored profile field unchanged. Omitted fields retain their existing value; an explicit null clears an optional field. Empty display name is invalid; empty bio is permitted and distinct from null.

Challenge consumption is process-local and atomic as specified by the identity protocol. The active challenge store is capped at 10,000 entries per process and at five active challenges per `(purpose, user_id)` pair. Expired challenges are removed before checking either limit; if a limit is still reached, a new challenge request fails with `resource_limit` and no existing unexpired challenge is evicted. A known, unexpired challenge is consumed before purpose/signature validation and durable mutation, so invalid proofs and failed writes also require a fresh challenge. No challenge or session secret is written to SQLite.

## 5. SQLite operating profile and data safety

The adapter uses SQLite WAL mode with `synchronous=FULL` and a finite busy timeout of 5 seconds. The process opens the database with a single-writer assumption; all database access goes through the storage adapter. WAL permits concurrent readers but does not permit a second Acord process to own the same database file. If a database is locked beyond the configured timeout, the operation returns a retryable storage-busy error and does not partially apply.

The database contains public identity keys and profile data, not private keys. It is not encrypted by this contract. The database file and its containing directory MUST be owned by the server account and inaccessible to other local users where the platform supports permission controls. On Unix-like targets, the intended modes are `0600` for database/WAL/SHM files and `0700` for the containing directory. Permission failures MUST be reported; they MUST NOT be silently ignored. Operators must protect backups to the same standard.

The adapter's `Backup(ctx, destination)` operation uses SQLite `VACUUM INTO` to create a consistent live snapshot, writes it to a private same-directory temporary file, syncs it, and publishes it without replacing an existing destination. Only the published destination is a valid backup; an abrupt process or machine failure may leave a hidden temporary file that operators may remove while the server is stopped. Restore is performed with the server stopped by opening the restored file through the normal migration/schema-validation path. Copying only the live main database file while writes are active is unsupported. See SQLite's [`VACUUM INTO` contract](https://www.sqlite.org/lang_vacuum.html) and [online backup guidance](https://sqlite.org/backup.html).

## 6. Required tests

The storage adapter must have integration tests using disposable local database files for:

- Migration from empty database to version 1 and repeat startup without reapplying migration 1.
- Rejection of newer/unknown schema versions and rollback after an injected migration failure.
- Account insert, lookup by ID/key/name, process restart persistence and all profile fields.
- User ID, public key and username uniqueness, including concurrent registration attempts.
- Username syntax and profile byte-length/control-character boundaries.
- Atomic profile update, optional-field clearing, and unchanged data after uniqueness or transaction failure.
- Disabled account persistence and lookup behavior.
- SQLite busy timeout/error mapping and backup/restore using the adapter operation.

Identity challenge and signature cases are covered by the conformance requirements in [user-identity-v1.md](../protocols/user-identity-v1.md); they are not storage-only tests.
