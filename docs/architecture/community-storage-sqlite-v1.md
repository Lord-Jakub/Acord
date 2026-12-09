# Community and Messaging SQLite Storage v1

- **Status:** Migration 2 implemented; Milestone 4 migration 3 is specified and not implemented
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

## Milestone 4 migration 3 — federated memberships and profile snapshots

Migration 3 extends schema version 2 without changing migrations 1 or 2. It runs in one SQLite transaction with foreign keys enabled and obtains the existing exclusive database lock. The server identity is unlocked before migration so it can bind existing local memberships to the current `server_id`. Migration failure rolls back fully and prevents readiness. All existing accounts, profiles, avatar blobs, communities, channels, messages, sequence values, owner assignment, memberships and timestamps MUST be preserved.

The migration rebuilds `memberships` so `user_id` is a stable global identity rather than a foreign key to a local `users` row. It adds `home_server_id` and permits the `owner` role. Every pre-existing membership is local to the current server and receives that server's canonical `server_id`; the membership matching `communities.owner_user_id` receives role `owner`. If an existing non-null owner has no membership row, migration fails rather than weakening the ownership invariant.

The migration rebuilds `messages` to remove local-user foreign keys from `author_user_id` and `deleted_by`. Existing IDs, authors, bodies/tombstones, timestamps, revisions, sequence numbers and idempotency keys are copied exactly. This allows remote authors and moderators while preserving stable global IDs. Existing local authors remain valid because they are active members after migration.

```sql
CREATE TABLE memberships (
  community_id TEXT NOT NULL REFERENCES communities(community_id) ON DELETE RESTRICT,
  user_id TEXT NOT NULL,
  home_server_id TEXT NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('owner','admin','member')),
  joined_at_ms INTEGER NOT NULL CHECK (joined_at_ms >= 0),
  PRIMARY KEY (community_id, user_id),
  UNIQUE (community_id, user_id, home_server_id),
  CHECK (length(user_id) = 63 AND substr(user_id,1,11) = 'acord:usr1:'),
  CHECK (length(home_server_id) = 63 AND substr(home_server_id,1,11) = 'acord:srv1:')
);
CREATE INDEX memberships_user ON memberships(user_id, community_id);
CREATE INDEX memberships_home_server ON memberships(community_id, home_server_id);

CREATE TABLE remote_member_profiles (
  community_id TEXT NOT NULL,
  user_id TEXT NOT NULL,
  home_server_id TEXT NOT NULL,
  username TEXT NOT NULL,
  display_name TEXT,
  bio TEXT,
  registered_at_ms INTEGER NOT NULL CHECK (registered_at_ms >= 0),
  profile_updated_at_ms INTEGER NOT NULL CHECK (profile_updated_at_ms >= 0),
  profile_observed_at_ms INTEGER NOT NULL CHECK (profile_observed_at_ms >= 0),
  avatar_media_type TEXT CHECK (avatar_media_type IN ('image/png','image/jpeg')),
  avatar_width INTEGER CHECK (avatar_width BETWEEN 1 AND 4096),
  avatar_height INTEGER CHECK (avatar_height BETWEEN 1 AND 4096),
  avatar_sha256 BLOB CHECK (avatar_sha256 IS NULL OR length(avatar_sha256) = 32),
  avatar_bytes BLOB CHECK (avatar_bytes IS NULL OR length(avatar_bytes) BETWEEN 1 AND 1048576),
  PRIMARY KEY (community_id, user_id),
  FOREIGN KEY (community_id, user_id, home_server_id) REFERENCES memberships(community_id, user_id, home_server_id) ON DELETE CASCADE,
  CHECK ((avatar_media_type IS NULL AND avatar_width IS NULL AND avatar_height IS NULL AND avatar_sha256 IS NULL AND avatar_bytes IS NULL)
      OR (avatar_media_type IS NOT NULL AND avatar_width IS NOT NULL AND avatar_height IS NOT NULL AND avatar_sha256 IS NOT NULL AND avatar_bytes IS NOT NULL)),
  CHECK (length(user_id) = 63 AND substr(user_id,1,11) = 'acord:usr1:'),
  CHECK (length(home_server_id) = 63 AND substr(home_server_id,1,11) = 'acord:srv1:')
);
CREATE INDEX remote_member_profiles_home ON remote_member_profiles(community_id, home_server_id, user_id);
```

Application validation MUST perform full canonical user/server ID validation; the SQL prefix/length checks are only a second line of defense. Local members continue to use `users`/`user_avatars` as their authoritative profile. `remote_member_profiles` stores only non-local community snapshots returned by a verified home server. `avatar_available` is derived from non-null `avatar_bytes`; the response bytes MUST match `avatar_sha256` and be normalized by avatar API v1 before insert. Profile data and avatar bytes are replaced atomically. On leave/removal, deleting the membership cascades to its remote profile snapshot/avatar, while messages remain and retain only their stable author IDs.

Migration copies memberships using the current server ID as `home_server_id`; for the owner row it sets role `owner`, otherwise it preserves `admin`/`member`. It then rebuilds messages with the same column definitions and constraints as v2 except `author_user_id` and `deleted_by` have no `users` foreign key. Unique constraints on `(channel_id, sequence)` and `(author_user_id, idempotency_key)` remain unchanged. Channels, local users, user avatars, communities and their local owner foreign key are unchanged.

After migration, message writes MUST still require an active matching membership. A remote user must never be treated as local merely because their `user_id` is known. The membership's `home_server_id` is checked against the verified profile snapshot on join. Snapshot refresh updates the profile row only; it cannot change the membership identity or home-server assignment in v1. A migration from an empty database applies migrations 1–3 in order; an existing schema v2 applies migration 3 only. Backups and restore include remote profile/avatar data and the schema migration ledger.

Migration 3 conformance covers empty and schema-v2 sources; preservation of every v2 row and unique sequence; owner-membership invariant; binding local memberships to the current server ID; remote membership without a local `users` row; message insert/tombstone by a remote member; remote profile/avatar atomicity and digest validation; leave cascade with message retention; failed migration rollback; restart persistence; and backup/restore across the new schema.
