# Acord Client/Server API v1

- **Status:** Implemented v1 contract
- **Version:** 1 (`/api/v1`)
- **Related:** [user identity v1](user-identity-v1.md), [community and messaging v1](community-messaging-v1.md), [avatar API v1](avatar-api-v1.md), [server/API deployment v1](../architecture/server-client-api-v1.md)

This document defines the HTTP and WebSocket boundary between independently built Acord clients and servers. JSON is UTF-8 RFC 8259. Requests are limited to 2 MiB; JSON decoders reject duplicate keys, unknown fields, invalid UTF-8 and trailing values. API clients use HTTPS/WSS except loopback development. TLS is transport protection; signed identity challenges authenticate the Acord server key.

## 1. Common rules

Base path is `/api/v1`. All times ending `_at_ms` are unsigned Unix milliseconds. IDs are canonical lowercase UUIDv4 strings unless a field explicitly uses an Acord identity string. Binary values are unpadded base64url. Responses use `application/json; charset=utf-8`; empty success responses have no body. Every response includes `X-Request-ID` (random UUIDv4). No API uses cookies. Authenticated requests send `Authorization: Bearer <token>`.

Errors have exactly this shape: `{"error":{"code":"...","message":"...","request_id":"<uuid>","details":{...}}}`; `details` is omitted except where defined below. `message` is safe for display but not stable; clients branch only on `code`. Codes: `malformed_request` (400), `authentication_failed` (401), `session_expired` (401), `forbidden` (403), `not_found` (404), `conflict` (409), `challenge_expired` (409), `registration_closed` (403), `username_unavailable` (409), `payload_too_large` (413), `rate_limited` (429, integer `Retry-After` seconds), `unsupported_media_type` (415), `unsupported_version` (426), `resource_limit` (503), `internal_error` (500). Login unknown-user, disabled-account and invalid-proof responses are indistinguishable. Identity-core errors retain the meanings in user identity v1.

Clients MUST NOT automatically retry mutations except when reusing their original idempotency key. A 5xx means outcome may be unknown; query state or retry with the same idempotency key. Server errors do not disclose SQL, paths, signatures, tokens or secrets.

## 2. CORS, browser and limits

Because credentials are explicit bearer headers and no cookies are used, servers MAY return `Access-Control-Allow-Origin: *`; they MUST NOT enable credentialed CORS. Allow methods `GET, POST, PUT, PATCH, DELETE, OPTIONS`; request headers `Authorization, Content-Type, Idempotency-Key, If-None-Match`; expose `ETag, Retry-After, X-Request-ID`. CORS is not authentication. WebSocket origins are checked against configured `web.allowed_origins`; default `*` is permitted only with first-frame ticket authentication and no cookies. Operators may restrict it. Static web hosts never proxy API data.

Header cap is 16 KiB. JSON/body cap is 2 MiB, except WebSocket message/event limits defined below. History `limit` defaults to 50, range 1–100. Invalid query combinations are 400. Servers rate-limit by source address before authentication and by account after authentication; defaults: registration challenge 5/minute/source, login challenge 20/minute/source, authenticated writes 60/minute/account, avatar upload 10/hour/account. Return 429 and `Retry-After`; limits may be lowered by server configuration. Logs MUST omit bearer tokens, challenge signatures, profile bio, avatar bytes and message bodies.

## 3. Endpoint contracts

All request/response field sets below are closed: unknown fields are rejected. Optional profile PATCH fields omitted means unchanged; explicit `null` clears nullable `display_name` or `bio`. Username is never nullable. For identity challenge JSON, `challenge_id` and `nonce` are unpadded base64url byte strings of 16 and 32 bytes respectively; public keys/signatures are base64url of exactly 32/64 bytes. Challenge `issued_at` and `expires_at` retain identity v1 Unix-second units. All other API timestamps use milliseconds. A challenge response has exactly `{version,server_id,user_id,root_public_key,purpose,challenge_id,nonce,issued_at,expires_at,server_root_public_key,server_signature}`; `version` is integer 1 and `purpose` is `register` or `login`. `root_public_key` is the user's key. Registration challenge request fields are `{root_public_key,username,display_name,bio,avatar_digest}`; optional values are required keys with JSON null when absent so the challenge maps unambiguously to the signed CBOR intent. Login challenge request is `{root_public_key}`. A registration completion signature is base64url. Identity proof and signature bytes are exactly those in identity v1; JSON field ordering never affects signatures.

| Method and path | Auth | Contract |
|---|---|---|
| `GET /server` | No | Returns `{server_id,root_public_key,api_version,registration_mode,message_max_bytes,community_id}`; public key is base64url 32 bytes; api version is integer `1`. |
| `POST /auth/registration-challenges` | No | Body is exact user identity v1 `RegistrationIntent`; response is exact signed `UserChallenge`. |
| `POST /auth/registrations` | No | Body `{challenge_id,signature,avatar_bytes}`; signature is 64 bytes. Avatar is null or base64url exact uploaded bytes matching signed digest. `201` returns public profile. Does not create a session. |
| `POST /auth/login-challenges` | No | Body `{root_public_key}` (32 bytes); response is signed user identity v1 login challenge, same shape for registered and unknown identities. |
| `POST /auth/sessions` | No | Body `{challenge_id,signature}`; response `201 {token,expires_at_ms,user}`. Token is 32 random bytes base64url. |
| `GET /session` | Yes | `{user_id,created_at_ms,expires_at_ms}`. |
| `DELETE /session` | Yes | `204`; revokes current token; repeating an already expired/revoked logout is treated as `204` only while the token was valid on request authentication. |
| `GET /me` | Yes | Current public profile. |
| `PATCH /me` | Yes | `{username?,display_name?,bio?}`; validates user identity v1 syntax and returns updated profile. Avatar fields are not accepted here. |
| `GET /users/{user_id}` | No | Public local profile, or the community's verified cached home-profile projection when the user is remote and known locally; 404 if unavailable. The JSON profile fields remain stable. |
| `GET /users/{user_id}/avatar` | No | Normalized local avatar or the verified cached avatar for a known remote profile; ETag and 300-second public cache. |
| `POST /users/{user_id}/profile-refresh` | Yes | Refreshes a known remote member's profile from its verified home descriptor; local accounts and non-members return 404. Body `{}`. |
| `PUT /me/avatar` | Yes | See avatar API v1; replaces current avatar atomically. |
| `DELETE /me/avatar` | Yes | Clears avatar; `204`, including when absent. |
| `GET /avatars/{avatar_ref}` | No | Normalized image bytes per avatar API v1. |
| `GET /community` | Yes | Current community and caller membership. |
| `GET /channels` | Yes | Active text channels ordered by creation time then ID. |
| `POST /channels` | Yes | Owner/admin; `{name}`; returns `201` channel. |
| `PATCH /community/members/{user_id}` | Yes | Owner only; `{role:"admin"|"member"}`; changes role. |
| `GET /channels/{channel_id}/messages` | Yes | History query and response per community/messaging v1. |
| `POST /channels/{channel_id}/messages` | Yes | Requires `Idempotency-Key: <UUIDv4>` and body `{body}`; response `201` or idempotent prior `200`. |
| `PATCH /messages/{message_id}` | Yes | `{expected_revision,body}`; author only; CAS update. |
| `DELETE /messages/{message_id}` | Yes | Author or owner/admin; tombstone; `204`. |
| `POST /session/ws-tickets` | Yes | `{ticket}` (32-byte random base64url), `{expires_at_ms}`; single-use, 30-second validity. |
| `GET /events` (WebSocket) | Ticket | Authenticated by first data frame as below. |

Profile JSON fields are `user_id`, `home_server_id`, `username`, `display_name`, `bio`, `avatar_ref`, `registered_at_ms`, `profile_updated_at_ms`, `account_status`. Nullable fields are explicit JSON null. `account_status` is `active` or `disabled`. `home_server_id` is the server identity string; `user_id` is the immutable user identity string. No response contains private key material. `GET /server` registration mode is `open` or `closed`; `message_max_bytes` is 1–16,777,216. A channel response is `{channel_id,community_id,name,kind,created_at_ms,created_by,last_sequence}`; a community response is `{community_id,display_name,owner_user_id,member_role}`. A session creation response's `expires_at_ms` is its absolute expiry; idle expiry is enforced server side.

Registration challenge completion consumes a known challenge exactly once, including invalid proof and persistence failure, as required by user identity v1. Challenge and avatar/account/membership writes are atomic for successful registration. Lost registration response is recovered by login, not by replaying the challenge.

## 4. Sessions and WebSocket authentication

Session tokens contain 32 CSPRNG bytes, encoded base64url without padding. Server stores only SHA-256(token) plus user ID and timestamps in process memory. Absolute lifetime is 7 days; idle lifetime is 24 hours, refreshed on authenticated HTTP requests. Restart invalidates all sessions. Client holds the token in memory only, never local vault/cache. Authentication failure has no token detail.

WebSocket handshake is `wss://host/api/v1/events` (loopback `ws://` allowed). No bearer token, ticket, cookie or identity proof appears in URL/query. Within 5 seconds of upgrade, client sends one UTF-8 JSON text frame exactly `{"type":"authenticate","ticket":"<base64url>"}`. Ticket is consumed atomically; success receives `{"type":"ready","api_version":1}`. No event is sent before ready. Failure closes with application code 4401. Tickets expire after 30 seconds and are single-use. Server allows 1 MiB incoming frame for control; outgoing message event payload is bounded by configured message limit plus 4 KiB metadata and absolute 16 MiB plus 4 KiB. Binary frames are rejected. Ping/pong is transport-level; idle connections close after 90 seconds without pong. A missed connection is repaired through message history, not replayed events.

## 5. Compatibility and conformance

Unknown API version paths return 404; unsupported major API versions return `unsupported_version` (426). Additive fields require a new minor capability negotiated from `/server`; v1 closed JSON objects do not accept unknown fields, so no v1 response field may be added silently. Breaking semantics require `/api/v2`. Preserve user identity v1 proof bytes exactly.

Conformance fixtures MUST cover every endpoint's valid shape and malformed/unknown fields; expired, reused and wrong-purpose challenges; generic login errors; session expiration/restart; CORS without credentials; WebSocket ticket expiry/replay/no-event-before-auth; request/rate limits; stale message revisions; and disconnect followed by history catch-up. Shared JSON fixtures for signed identity values reuse `test-vectors/user-identity-v1.json`.
