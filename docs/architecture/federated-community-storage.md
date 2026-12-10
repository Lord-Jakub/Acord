# Federated Community Storage v1

- **Status:** Implemented storage foundation for Milestone 4; application/API integration is in progress.
- **Related:** [SQLite user storage v1](user-storage-sqlite-v1.md), [cross-server membership v1](../protocols/cross-server-membership-v1.md), [federated community API v1](../protocols/federated-community-v1.md), [ADR-007](../decisions/ADR-007-milestone-4-peer-mesh-and-profile-policy.md).

## Ownership

`internal/adapters/storage/sqlite` owns durable community membership, message rows, and the community-local copy of a verified remote public profile. The home server remains authoritative for the remote account and profile. Remote profile bytes are a cache and do not authenticate a user or grant membership.

## Migration 3

`migrations/003_users.sql` upgrades the M3 schema transactionally. It preserves rows while rebuilding `memberships` without a foreign key to local `users`, and `messages` without local-user foreign keys on `author_user_id` or `deleted_by`. Channels, communities, uniqueness, ordering and tombstone constraints remain enforced. This permits stable remote `user_id` values in membership and message author fields without creating fake local accounts.

`remote_profiles` stores home server identity/key, the exact accepted signed home descriptor required for refresh, user identity/key, public profile fields, normalized avatar bytes/digest/media type and `profile_observed_at_ms`. Profile and membership are written in one transaction by `JoinFederated`. The adapter independently checks identity/key correspondence, profile syntax, timestamps, avatar size/media and SHA-256. Callers must verify descriptor/profile attestations, the nonce and route policy before invoking it.

Repeated joins refresh the snapshot while preserving the original role and `joined_at_ms`. `LeaveFederated` deletes the membership and cached remote profile atomically; message history and author IDs remain on the community host. The server-side membership lifecycle challenge/session remains process local as specified by cross-server membership v1.

## Entry points and tests

- `Store.JoinFederated`, `Store.GetRemoteProfile`, and `Store.LeaveFederated` in `internal/adapters/storage/sqlite/store.go`.
- Schema version 3 is applied by the existing ordered transaction migration runner.
- Tests: `GOCACHE=/tmp/acord-go-cache go test ./internal/adapters/storage/sqlite` covers v2 data preservation, remote profile persistence, idempotent membership, remote message authorship, and leave cleanup.

The API v2 journey is not yet complete; do not treat direct storage calls as a public compatibility contract.
