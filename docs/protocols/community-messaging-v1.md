# Community and Messaging v1

- **Status:** Proposed normative Milestone 3 behavior
- **Version:** 1
- **Related:** [client/server API v1](client-server-api-v1.md), [SQLite community storage v1](../architecture/community-storage-sqlite-v1.md), [system design](../architecture/milestone-3-system-design.md)

## 1. Model and identifiers

An Acord server owns exactly one community in this version. It has a stable UUIDv4 `community_id`, a display name, exactly one optional owner account, zero or more channels, and local memberships. Registration creates `member` membership atomically with the account. No federation or remote membership is implied. Community and channel metadata are server-authoritative.

All UUIDs are canonical lowercase UUIDv4 strings. A channel has `channel_id`, `community_id`, `name`, `kind:"text"`, `created_at_ms`, `created_by`, `last_sequence`. Channel names match `[a-z0-9][a-z0-9_-]{0,63}` and are unique within the community; maximum 100 channels. `general` is created at migration. Only owner/admin may create channels. Channel deletion, rename, custom roles and private channels are excluded.

Roles are `owner`, `admin`, and `member`. Owner is represented by the singleton community's `owner_user_id`, not an ordinary assignable role. Owner may set any other active member to `admin` or `member`; owner cannot demote or replace self through API. Admin cannot manage roles. No account-delete API exists in v1. A local maintenance command may claim an owner only if none exists.

## 2. Authorization

| Action | Member | Admin | Owner |
|---|---:|---:|---:|
| Read community, channels and messages | Yes | Yes | Yes |
| Send message | Yes | Yes | Yes |
| Edit own message | Yes | Yes | Yes |
| Delete own or any message | Own only | Any | Any |
| Create channel | No | Yes | Yes |
| Assign/demote admin | No | No | Yes |

Authentication resolves an active local account before permissions are checked. Non-members and unknown channels/messages return 404 to avoid disclosing resource existence. A known member without permission receives 403. Every mutation checks membership and role in the same transaction or against a current authoritative snapshot; cached client role is never authorization.

## 3. Messages and ordering

Message representation: `{message_id,channel_id,sequence,author_user_id,body,created_at_ms,edited_at_ms,deleted_at_ms,deleted_by,revision}`. `sequence` is a positive signed 64-bit integer allocated per channel, strictly increasing without reuse. `revision` starts at 1 and increments on every edit or first deletion. Message order is sequence ascending; timestamps do not define order.

Body is plain UTF-8 text. Preserve supplied Unicode and LF/tab; reject NUL, C0 controls other than LF/tab, DEL, invalid UTF-8, and empty/whitespace-only bodies. No HTML, Markdown rendering requirement, attachment, mention processing or embedded control syntax is defined. Maximum is server-configured `message_max_bytes`, default 1,048,576 bytes; valid range 1–16,777,216. Limit is UTF-8 bytes before storage, not rune count. Client SHOULD warn before the limit; server is authoritative.

`POST /channels/{id}/messages` requires a UUIDv4 Idempotency-Key unique per author for the server's retention lifetime (messages are retained indefinitely in M3). On first success the server assigns UUIDv4 ID, next sequence and current server time in one transaction. Repeating same key and identical normalized body returns the original resource with 200 and creates no event/sequence. Same key with different body returns 409 `conflict`. Client retries uncertain delivery only with the same key.

`GET .../messages?limit=N&before_sequence=S` returns the page immediately before S (exclusive), in ascending sequence order. Without a cursor it returns the latest N messages. Optional `after_sequence=S` returns messages strictly after S in ascending order, capped at N. `before_sequence` and `after_sequence` cannot coexist. Response is `{items,has_more,next_sequence}`; `next_sequence` is the greatest sequence returned, or the supplied cursor if empty. For `after_sequence`, `has_more` signals more rows beyond the page; for latest/before it signals older rows. Deleted entries remain tombstones and count toward pagination. A reconnect uses the last contiguous sequence and `after_sequence` until `has_more=false`.

`PATCH /messages/{id}` requires `{expected_revision,body}`. Only author may edit; body follows creation validation. Compare-and-swap expected revision must match. Success increments revision, sets `edited_at_ms`, preserves ID/sequence/author and emits update. Stale revision returns 409 `conflict` with `details:{current_revision}`; clients refetch. No edit history is retained or exposed.

Delete by author/admin/owner sets body null, `deleted_at_ms`, `deleted_by`, increments revision once. Sequence and author remain. Repeated delete returns 204 and does not change timestamps or emit a second event. Deletion is irreversible through v1 API. Profile/message retention is indefinite; backup/export behavior follows SQLite storage v1.

## 4. Live event contract

Events are ephemeral, emitted only to authenticated members subscribed to the channel. Envelope fields: `{event_id,type,channel_id,sequence,occurred_at_ms,message}` where `event_id` is UUIDv4, `type` is `message.created|message.updated|message.deleted`, and `message` is the complete current representation. Events may be duplicated, delayed or missed across reconnects; clients deduplicate by `(channel_id,sequence,revision)` and reconcile using history. No ordering guarantee across channels. Within one connected channel, server emits in sequence order for creates; edits/deletes may reference older sequence and are ordered by server commit time. A client replaces an item only with higher revision; a tombstone wins permanently.

The server does not queue for offline recipients or acknowledge durable delivery. It may close slow subscribers rather than buffer without bound. Client reconnect uses bounded exponential backoff and retrieves history. A WebSocket event is not a persistence acknowledgment: mutation HTTP response is authoritative.

## 5. Conformance

Test sequence allocation under concurrent creates; idempotency same-key/same-body and changed-body; page boundaries with gaps caused by retained tombstones; stale revision; all author/admin/owner permission combinations; account registration auto-membership; role assignment; empty/control/invalid UTF-8 and byte-limit bodies; delete redaction from API, event and database; duplicate/out-of-order events; disconnect and cursor catch-up; restart persistence. Independent implementations MUST agree on JSON field semantics and ordering.
