# Acord Federated Community Client API v1

- **Status:** Normative Milestone 4 implementation contract; policy decisions recorded in [ADR-007](../decisions/ADR-007-milestone-4-peer-mesh-and-profile-policy.md)
- **Version:** 1 (client API binding `/api/v2`)
- **Scope:** Client read/write access to a community on a server other than the user's home server
- **Related:** [client/server API v1](client-server-api-v1.md), [community and messaging v1](community-messaging-v1.md), [cross-server membership v1](cross-server-membership-v1.md), [federation v1](federation-v1.md)

## 1. Ownership and connection model

The client connects directly to the community server. The community server remains authoritative for community, channels, memberships, roles, message order, message history and moderation. The user's home server remains authoritative for the user's account/profile. The home server does not receive community message bodies as a side effect of membership or chat use.

The client's user identity is the stable user ID and root key from user identity v1. A membership created by [cross-server membership v1](cross-server-membership-v1.md) authorizes community-scoped API access but does not create a local home account on the community server. Authorization MUST be checked against the community server's current membership state for each request; a client profile cache or home-server claim never grants permission.

## 2. Community API v2

All JSON uses UTF-8 RFC 8259 with closed request/response field sets, duplicate-key rejection and the common error/request-ID rules from client/server API v1. IDs and timestamp semantics are unchanged from community/messaging v1. Binary values are unpadded base64url. API v1 remains available for M3 local accounts; a server MUST NOT silently reinterpret a v1 local session as a federated membership session.

| Method and path | Auth | Contract |
|---|---|---|
| `GET /api/v2/communities/{community_id}` | No | Public community descriptor `{community_id,community_server_id,display_name,channels_public,federated_membership}`; `channels_public` is boolean and `federated_membership` is `open` or `closed` from config v4. |
| `GET /api/v2/community` | No | Returns the singleton community descriptor so a client entering a server can discover its community ID before confirming a join. |
| `GET /api/v2/communities/{community_id}/channels` | Yes | Active text channels ordered by creation time then ID; caller must be an active member. |
| `GET /api/v2/communities/{community_id}/members/{user_id}` | Yes | Current community-local profile projection for an active member, or 404. Caller must be a community member. |
| `POST /api/v2/communities/{community_id}/members/{user_id}/profile-refresh` | Yes | Body `{}`. Use an active authenticated federation connection to the home server if available; otherwise use the previously verified, unexpired home-server descriptor and endpoint. Fetch current public profile using federation v1 and return the refreshed projection or `home_server_unavailable`. If neither route is available, return `home_server_unavailable` and leave the snapshot unchanged. Caller must be a community member. The client MUST call this when the profile view opens, after rendering the cached snapshot. |
| `GET /api/v2/communities/{community_id}/members/{user_id}/avatar` | Yes | Cached normalized avatar bytes from the verified profile snapshot; supports ETag/304. Caller must be a community member. |
| `GET /api/v2/communities/{community_id}/channels/{channel_id}/messages` | Yes | History pagination semantics from community/messaging v1. |
| `POST /api/v2/communities/{community_id}/channels/{channel_id}/messages` | Yes | Message creation and idempotency semantics from community/messaging v1. |
| `PATCH /api/v2/communities/{community_id}/messages/{message_id}` | Yes | Edit semantics from community/messaging v1. |
| `DELETE /api/v2/communities/{community_id}/messages/{message_id}` | Yes | Delete/tombstone semantics from community/messaging v1. |
| `POST /api/v2/communities/{community_id}/session/ws-tickets` | Yes | Single-use 32-byte random ticket with 30-second validity. |
| `DELETE /api/v2/communities/{community_id}/session` | Yes | Revokes only the caller's scoped session; it does not leave the community. |
| `GET /api/v2/communities/{community_id}/events` (WebSocket) | Ticket | Live community message events with the event envelope and reconnect/history behavior from community/messaging v1. |

The `profile` projection has exactly:

```text
{user_id,home_server_id,username,display_name,bio,registered_at_ms,
 profile_updated_at_ms,account_status,avatar_available,profile_observed_at_ms}
```

`display_name` and `bio` are JSON string or null. `account_status` is always `active`; disabled accounts cannot join. `avatar_available` is boolean. `profile_observed_at_ms` is the community server's fetch time in Unix milliseconds. The projection deliberately does not expose a home-server avatar reference as if it were a community-server path. The avatar route returns the exact normalized image bytes, content type, content length, ETag, `X-Content-Type-Options: nosniff`, and `Cache-Control: private, max-age=300`. The ETag is the quoted lowercase hex SHA-256 digest of normalized bytes.

Message representations retain `author_user_id` as the immutable global user ID. The conversation UI MUST resolve each distinct author through the community member profile endpoint and cache results for the current community session. It MUST show a neutral fallback when profile data is unavailable. Clicking a message author's display name or avatar opens the profile view for that exact `user_id`; it MUST NOT derive identity from a display name, avatar URL or username. On opening, the profile view MUST immediately render the most recent community snapshot, label its observation time, and automatically invoke `profile-refresh`. While the request is pending it MUST indicate refresh state. A successful response atomically replaces the displayed snapshot; on failure the previous snapshot remains visible with its observation time and an unavailable/stale indication. Reopening the view may trigger another refresh, subject to API rate limits. No background/push refresh is promised.

## 3. Profile snapshot behavior

On successful join, the community server stores the verified home profile projection and normalized avatar bytes (if any). This is a community-local read cache, not a second home account. It is refreshed at join and automatically when a member profile view is opened using the profile-refresh operation. V1 defines no push notification or background synchronization when the home profile changes. A refresh is an idempotent read; it replaces the stored projection/blob atomically only after the signed home response and avatar digest validate. Failed refresh MUST leave the previous cached snapshot unchanged.

A removed member's snapshot/avatar becomes inaccessible immediately. The community server deletes or tombstones cached remote profile bytes according to its configured retention policy; the M4 prototype default is to delete them when the membership is removed. Message tombstones retain `author_user_id` but do not disclose the removed member's cached bio or avatar.

## 4. Message and session semantics

Message authorization, sequence allocation, body validation, idempotency keys, edits, deletion and history ordering MUST match community/messaging v1. The community server stores one canonical copy of each message. A message author is the user identity that completed the community join; locally assigned account IDs MUST NOT replace `author_user_id` on the wire.

The join response issues a random opaque 32-byte bearer token scoped to exactly `(community_server_id, community_id, user_id)`. API v2 requests send `Authorization: Bearer <token>`; tokens MUST NOT appear in URLs, WebSocket query parameters, logs, local vaults or caches. Sessions are held in memory, have a seven-day absolute expiry and 24-hour idle expiry, and are invalidated on server restart, following client/server API v1. A token for one community or server MUST NOT authorize another.

WebSocket authentication uses the ticket as the first text frame after upgrade, exactly as client/server API v1, but the ticket is scoped to the community session and community ID. No event is sent before successful authentication. Events remain ephemeral; reconnect uses the last contiguous per-channel sequence and history catch-up. There is no federation queue or delivery guarantee in M4.

## 5. Limits, errors and retry rules

The v1 API limits apply: 16 KiB headers, 2 MiB JSON requests, configured message limit with 16 MiB absolute ceiling, history page size 1–100, and WebSocket limits from client/server API v1. Profile refresh is limited to 30 requests per minute per member and 120 per minute per authenticated home server. Cached avatar bytes are at most 1 MiB and must pass avatar API v1 validation.

In addition to common errors, API v2 defines `membership_required` (403), `membership_removed` (403), `home_server_unavailable` (503), `home_profile_invalid` (502; the home endpoint returned `not_found`, a disabled account, or a profile the server could not validate), and `profile_unavailable` (404). A profile refresh that fails with either 503 or 502 leaves cached data intact. Clients MUST NOT retry message writes with a new idempotency key after an uncertain result; they reuse the same key as in community/messaging v1. A 429 response includes integer `Retry-After` seconds.

## 6. Compatibility and security

API v2 has separate routes because membership and sessions are community-scoped and remote users are not local rows in the M3 account model. V1 routes retain their existing contract. Unknown API v2 fields, unsupported media and invalid identity IDs are rejected. A future breaking change requires `/api/v3`.

Profile and avatar responses are public account data visible to active community members. A malicious home server can lie about any profile field; a valid signature authenticates the issuer, not the truth of the content. Active account status is checked on join; disabling the home account later does not automatically revoke remote membership/session in v1. The UI SHOULD label profile origin/home server and MUST render bio as inert text. The community server MUST verify the signed profile and image digest before serving cached content. Avatar media is never HTML or executable data. No message is represented as end-to-end encrypted by this API.

## 7. Conformance

Conformance must cover two independent servers, a user registered at home server A joining community B, rejected invalid proof, home profile/avatar validation, member authorization, message create/edit/delete/history, live event receipt, reconnect/history fill, clicked author profile lookup, missing/deleted avatar fallback, automatic refresh on profile open, home-server outage/disabled account with cache preservation, scope-confused tokens, session restart, rate and size limits, and removed-member profile access. A conformance trace MUST show that community messages are sent to B and are not copied to A.
