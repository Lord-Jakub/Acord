# Community and Messaging SQLite Storage v1

- **Status:** Proposed Milestone 3 migration contract
- **Database migration:** version 2; migration 1 is immutable
- **Related:** [user storage SQLite v1](user-storage-sqlite-v1.md), [community/messaging v1](../protocols/community-messaging-v1.md), [avatar API v1](../protocols/avatar-api-v1.md)

Migration 2 extends the existing private SQLite account database. It MUST preserve users/profile values and remain atomic. Use foreign keys, WAL and `synchronous=FULL` as migration 1; retain process-exclusive database lock and safe `VACUUM INTO` backups. Timestamps are non-negative Unix milliseconds. IDs are canonical lowercase UUIDv4 text except existing `user_id` strings.

## Schema

```sql
CREATE TABLE communities (
  singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
  community_id TEXT NOT NULL UNIQUE,
  display_name TEXT NOT NULL,
  owner_user_id TEXT REFERENCES users(user_id) ON DELETE RESTRICT,
  created_at_ms INTEGER NOT NULL CHECK (created_at_ms >= 0)
);
CREATE TABLE channels (
  channel_id TEXT PRIMARY KEY,
  community_id TEXT NOT NULL REFERENCES communities(community_id) ON DELETE RESTRICT,
  name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind = 'text'),
  created_at_ms INTEGER NOT NULL CHECK (created_at_ms >= 0),
  created_by TEXT REFERENCES users(user_id) ON DELETE RESTRICT,
  last_sequence INTEGER NOT NULL DEFAULT 0 CHECK (last_sequence >= 0),
  UNIQUE (community_id, name)
);
CREATE TABLE memberships (
  community_id TEXT NOT NULL REFERENCES communities(community_id) ON DELETE RESTRICT,
  user_id TEXT NOT NULL REFERENCES users(user_id) ON DELETE RESTRICT,
  role TEXT NOT NULL CHECK (role IN ('admin','member')),
  joined_at_ms INTEGER NOT NULL CHECK (joined_at_ms >= 0),
  PRIMARY KEY (community_id, user_id)
);
CREATE TABLE user_avatars (
  user_id TEXT PRIMARY KEY REFERENCES users(user_id) ON DELETE RESTRICT,
  avatar_ref TEXT NOT NULL UNIQUE,
  media_type TEXT NOT NULL CHECK (media_type IN ('image/png','image/jpeg')),
  width INTEGER NOT NULL CHECK (width BETWEEN 1 AND 4096),
  height INTEGER NOT NULL CHECK (height BETWEEN 1 AND 4096),
  sha256 BLOB NOT NULL CHECK (length(sha256) = 32),
  image_bytes BLOB NOT NULL CHECK (length(image_bytes) BETWEEN 1 AND 1048576),
  updated_at_ms INTEGER NOT NULL CHECK (updated_at_ms >= 0)
);
CREATE TABLE messages (
  message_id TEXT PRIMARY KEY,
  channel_id TEXT NOT NULL REFERENCES channels(channel_id) ON DELETE RESTRICT,
  sequence INTEGER NOT NULL CHECK (sequence > 0),
  author_user_id TEXT NOT NULL REFERENCES users(user_id) ON DELETE RESTRICT,
  body TEXT,
  created_at_ms INTEGER NOT NULL CHECK (created_at_ms >= 0),
  edited_at_ms INTEGER,
  deleted_at_ms INTEGER,
  deleted_by TEXT REFERENCES users(user_id) ON DELETE RESTRICT,
  revision INTEGER NOT NULL CHECK (revision >= 1),
  idempotency_key TEXT NOT NULL,
  UNIQUE (channel_id, sequence),
  UNIQUE (author_user_id, idempotency_key),
  CHECK ((deleted_at_ms IS NULL AND deleted_by IS NULL AND body IS NOT NULL)
      OR (deleted_at_ms IS NOT NULL AND deleted_by IS NOT NULL AND body IS NULL))
);
CREATE INDEX messages_channel_sequence ON messages(channel_id, sequence DESC);
CREATE INDEX memberships_user ON memberships(user_id, community_id);
```

Existing `users.avatar_ref` remains and is set/cleared in the same transaction as the avatar row. Application validation additionally enforces UUIDs, names, UTF-8, body limits and role rules. SQL constraints are a second line of defense. Migration inserts one community and its `general` channel with generated stable IDs; name comes from config on first creation. The system-created initial channel has `created_by=NULL` because no owner account need exist at migration time; user-created channels require a creator. Migration is idempotent under the schema migration ledger, not by rerunning individual DDL.

## Atomic operations and lifecycle

- Registration: insert user, optional normalized avatar/ref, and `member` membership in one transaction. Any failure rolls all back.
- Owner claim: conditional update `owner_user_id IS NULL`, verifying active user and membership. No second owner.
- Message create: begin immediate transaction; look up `(author_user_id,idempotency_key)`; compare body for retry; otherwise increment channel `last_sequence`, insert message at that sequence; commit before notifying subscribers.
- Edit: update only where message ID, expected revision, author and undeleted; increment revision and set edit time in same statement/transaction.
- Delete: update only undeleted row with permitted actor, set body NULL, deletion fields, revision+1. Repeated delete reads existing tombstone and succeeds without mutation.
- Avatar replace/delete: update users.avatar_ref and avatar row atomically; bad input leaves prior data untouched.
- Channel create and role changes are transactional and enforce uniqueness/membership.

Messages, tombstones, accounts and avatars are retained indefinitely in M3. No account/community/channel deletion is exposed. Backup includes all tables/blobs; restore is supported using the existing SQLite backup workflow and migration checks. WAL sidecars must be checkpointed by the backup API, not copied as ordinary files.

## Migration and conformance

Test migration from empty database and exact supported v1 fixture, including preservation of user/profile fields; migration rollback on failure; foreign keys/checks/unique constraints; concurrent sequence allocation; idempotency conflict; expected-revision race; deletion body erasure; registration/owner/avatar atomicity; restart persistence; backup/restore; and exclusive process lock. Migration 1 source and checksums are not edited. A future schema change adds migration 3 rather than rewriting this migration.
