-- Federation adds users whose identities and accounts are owned by another
-- server. Rebuild only the two tables whose local-user foreign keys cannot
-- represent remote authors; preserve all existing local rows and constraints.
CREATE TABLE memberships_v3 (
  community_id TEXT NOT NULL REFERENCES communities(community_id) ON DELETE RESTRICT,
  user_id TEXT NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('admin','member')),
  joined_at_ms INTEGER NOT NULL CHECK (joined_at_ms >= 0),
  PRIMARY KEY (community_id, user_id)
);
INSERT INTO memberships_v3 SELECT community_id, user_id, role, joined_at_ms FROM memberships;
DROP TABLE memberships;
ALTER TABLE memberships_v3 RENAME TO memberships;

CREATE TABLE messages_v3 (
  message_id TEXT PRIMARY KEY,
  channel_id TEXT NOT NULL REFERENCES channels(channel_id) ON DELETE RESTRICT,
  sequence INTEGER NOT NULL CHECK (sequence > 0),
  author_user_id TEXT NOT NULL,
  body TEXT,
  created_at_ms INTEGER NOT NULL CHECK (created_at_ms >= 0),
  edited_at_ms INTEGER,
  deleted_at_ms INTEGER,
  deleted_by TEXT,
  revision INTEGER NOT NULL CHECK (revision >= 1),
  idempotency_key TEXT NOT NULL,
  UNIQUE (channel_id, sequence),
  UNIQUE (author_user_id, idempotency_key),
  CHECK ((deleted_at_ms IS NULL AND deleted_by IS NULL AND body IS NOT NULL)
      OR (deleted_at_ms IS NOT NULL AND deleted_by IS NOT NULL AND body IS NULL))
);
INSERT INTO messages_v3 SELECT message_id, channel_id, sequence, author_user_id, body,
  created_at_ms, edited_at_ms, deleted_at_ms, deleted_by, revision, idempotency_key FROM messages;
DROP TABLE messages;
ALTER TABLE messages_v3 RENAME TO messages;
CREATE INDEX messages_channel_sequence ON messages(channel_id, sequence DESC);
CREATE INDEX memberships_user ON memberships(user_id, community_id);

CREATE TABLE remote_profiles (
  user_id TEXT PRIMARY KEY,
  home_server_id TEXT NOT NULL,
  home_root_public_key BLOB NOT NULL CHECK (length(home_root_public_key) = 32),
  home_descriptor_payload BLOB NOT NULL CHECK (length(home_descriptor_payload) BETWEEN 1 AND 16384),
  home_descriptor_signature BLOB NOT NULL CHECK (length(home_descriptor_signature) = 64),
  user_root_public_key BLOB NOT NULL CHECK (length(user_root_public_key) = 32),
  username TEXT NOT NULL,
  display_name TEXT,
  bio TEXT,
  registered_at_ms INTEGER NOT NULL CHECK (registered_at_ms >= 0),
  profile_updated_at_ms INTEGER NOT NULL CHECK (profile_updated_at_ms >= registered_at_ms),
  avatar_ref TEXT,
  avatar_media_type TEXT CHECK (avatar_media_type IN ('image/png','image/jpeg')),
  avatar_sha256 BLOB CHECK (avatar_sha256 IS NULL OR length(avatar_sha256) = 32),
  avatar_bytes BLOB CHECK (avatar_bytes IS NULL OR length(avatar_bytes) BETWEEN 1 AND 1048576),
  profile_observed_at_ms INTEGER NOT NULL CHECK (profile_observed_at_ms >= 0),
  CHECK ((avatar_ref IS NULL AND avatar_media_type IS NULL AND avatar_sha256 IS NULL AND avatar_bytes IS NULL)
      OR (avatar_ref IS NOT NULL AND avatar_media_type IS NOT NULL AND avatar_sha256 IS NOT NULL AND avatar_bytes IS NOT NULL))
);
