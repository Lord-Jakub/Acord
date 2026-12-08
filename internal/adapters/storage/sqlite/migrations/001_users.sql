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
