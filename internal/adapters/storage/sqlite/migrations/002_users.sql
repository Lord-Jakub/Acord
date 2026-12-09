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
