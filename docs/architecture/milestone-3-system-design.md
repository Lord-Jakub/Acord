# Milestone 3 System Design

- **Status:** Proposed implementation architecture
- **Version:** 1
- **Scope:** Single-server desktop and web client, local identity storage, account API, community/channel membership, avatars and text messaging
- **Owner decisions:** Recorded in [ADR-006](../decisions/ADR-006-go-desktop-and-web-client.md) and the [Milestone 3 plan](../development/MILESTONE-3-PLAN.md)

## 1. Goals and boundaries

Milestone 3 delivers a usable Acord client for one server. It must not depend at runtime on a central Acord login, directory, relay, application proxy, telemetry or push service. A client chooses the server address; every account, profile, community and message API request goes directly to that server.

The desktop app bundles its frontend locally in Wails v3. The web client is the same Svelte/TypeScript/Vite frontend built as static files; the project owner provides an official deployment and anyone may host the files. A web client host supplies code only and does not proxy API traffic. Web users trust their selected code origin. Desktop users can run locally installed code without trusting their home server to deliver UI assets.

The interface uses a Discord-inspired server/community rail, channel list, central conversation, composer and optional member/profile panel. Acord owns its visual identity and assets. This milestone includes plain-text message creation, edit and delete. Federation, direct messages, E2E encryption, attachments, advanced moderation, offline sends and production-scale reliability are outside scope.

## 2. Component map

```text
Wails desktop (Go host) ──┐
                          ├── shared frontend/API client ── HTTPS/WSS ── Acord server
Self-hosted/official web ─┘                                  │
                                                             ├── account service
                                                             ├── community/message service
                                                             └── SQLite adapter
```

| Component | Proposed source location | Owns | Must not own |
|---|---|---|---|
| Server composition root | `cmd/acord-server` | Config, listener and dependency lifecycle | Protocol rules or SQL queries |
| Identity core | `internal/useridentity` | Identity v1 entropy/key/ID/proof semantics | Client UI or key-at-rest file format |
| Account service | `internal/useraccount` | Registration/login use cases, profiles and account principals | HTTP routes or session token encoding |
| Client API adapter | `internal/adapters/transport/httpapi` | HTTP/JSON decoding, auth middleware, WebSocket upgrade and error mapping | Identity/account/community policy |
| Community/messaging application services | `internal/community`, `internal/messaging` (planned) | Membership, channels, messages, authorization and sequences | SQLite driver types or UI state |
| SQLite adapter | `internal/adapters/storage/sqlite` | Versioned schema, constraints and atomic persistence | Wire JSON, client sessions, private keys |
| Shared frontend | `client/frontend` (planned) | Discord-inspired views, API client, state, local web adapter | Server authority, secret logging or remote executable UI loading |
| Desktop host | `client/desktop` (planned, Wails v3) | Local app lifecycle, embedded frontend, vault/cache file adapter | Home-server account data authority |
| Web entry point | `client/web` (planned) | Static build and browser vault/cache adapter | Central identity/account service |

## 2.1 Client screens and interaction model

The shared frontend has these user-facing states: server add/verify; create or restore identity and confirm recovery words; unlock/lock local vault; register/sign in; profile/avatar edit; connected community view; offline cached view; and reconnect/error state. New accounts proceed from identity backup to server-local username/profile registration and then login. Returning users select a remembered server, unlock the vault and prove identity through login; no server password exists.

The primary conversation view follows the accepted Discord-inspired structure: a narrow server/community rail, channel navigation, central channel timeline and composer, plus an optional member/profile panel. On narrow windows the side panels collapse behind navigation controls; message timeline remains the primary area. Use Acord colors, typography, logos and icons. Do not copy Discord assets or label Acord servers as Discord servers. Message rows show author, timestamp, edited state and deletion tombstone; own-message edit/delete controls and owner/admin delete controls appear only when permitted by the client's current role, while the server independently enforces permissions. Composer shows byte-limit usage, disables submit while offline or over limit, and reports uncertain sends so the same idempotency key can be retried.

Connection status is visible. Offline mode is explicitly read-only and marks cached messages stale. Reconnect fetches history before treating the displayed timeline as current. Errors preserve unsent text locally in memory for the active view, but there is no durable outbound queue. Forms expose field-level validation without presenting cryptographic internals; recovery phrase display is isolated from ordinary screens and confirmed before vault persistence. Keyboard navigation, focus visibility, semantic controls and screen-reader labels are required for every primary action.

Dependency direction is UI → client API client → versioned HTTP/WS contracts → server API adapter → application services → store interfaces → SQLite adapter. UI types do not enter server domain models. The Go identity package is reused natively by Wails; the feasibility spike tests compiling it to WebAssembly for the web build. If that is not practical, a TypeScript implementation must pass the same published vectors.

## 3. Source-of-truth and data ownership

| Data | Authority | Client copy |
|---|---|---|
| User root identity | User-held entropy/recovery phrase and derived key | Encrypted local vault; private key only in memory while unlocked |
| Local username/profile/avatar | Home server SQLite database | Display/cache copy; server wins after reconnect |
| Community, membership, channels | Community's Acord server SQLite database | Cached for navigation/offline read |
| Messages and edit/delete state | Community server SQLite database | Bounded recent-history cache; server sequence resolves ordering |
| Sessions | Server process memory | Bearer token memory only; never vault-persisted |
| Challenges and WebSocket tickets | Server process memory | Single use; process restart invalidates them |
| Theme/window/server bookmarks | Client local settings | Local-only; may survive restart |

The server is authoritative for community and account data. A local message cache supports offline reading only. Sending or mutating messages requires a live connection. On reconnect, the client queries from its last channel sequence and replaces stale cached message state, including delete tombstones.

## 4. Server startup and initial community

Config v3 retains all v2 identity, network, health, logging, storage and registration fields and adds a client API listener, community display name and configured message limit. The API listener defaults to loopback. Remote use requires HTTPS/WSS termination, normally at an operator reverse proxy; the existing health API remains loopback-only.

Migration 2 creates one community row and a `general` text channel, in addition to account/avatar/membership/message tables. Registration auto-joins the account as `member` in the same SQLite transaction that stores the account. No user can access community endpoints without an active local membership.

The local server operator claims the initial owner using the documented `acord-server community set-owner` maintenance command while the server is stopped. Local database access is the authority for that command. The owner can promote/demote administrators over the authenticated API. There is exactly one owner; Milestone 3 does not provide ownership transfer or recovery if the owner account is permanently unavailable beyond the local operator command.

## 5. Registration, login and client session lifecycle

1. Client creates/imports identity locally, unlocks the passphrase-protected vault and obtains the server's signed challenge.
2. Before signing, client verifies server ID, root public key, purpose, user ID, expiry and signature per user identity v1.
3. Registration challenge binds the exact username/profile and optional avatar digest. Completion sends the signature and original image bytes; the server verifies and normalizes image bytes before one atomic account/avatar/membership transaction.
4. Registration returns the account but no session. The client then performs the login challenge exchange.
5. Login returns a random opaque session token. The frontend keeps it in memory and sends it using `Authorization: Bearer`. No cookies or ambient browser credentials are used.
6. Sessions live only in server memory, expire after the limits in client-server API v1, are revoked by logout, and all become invalid when the server restarts. On application restart, the client unlocks its local vault and signs in again.
7. A WebSocket ticket is minted over authenticated HTTPS, expires quickly and can be used once. The ticket is sent as the first WebSocket data frame, never in the URL or logs.

## 6. Community and message lifecycle

- All active registered accounts are community members by default.
- Owner/admin can create text channels and assign/demote admins. Channel deletion and custom roles are deferred.
- Members can read/send in active channels. Authors can edit/delete only their own messages. Owner/admin can delete any message. No one can edit another author's message in M3.
- Message creation allocates the channel sequence and persists the message in one transaction. Duplicate client idempotency keys return the original message.
- Edits preserve message ID and sequence, increment revision and emit an update. There is no revision-history API.
- Deletes clear body text and persist a tombstone with deletion time/actor. Repeating deletion is idempotent. History and WebSocket events disclose tombstone state, not the deleted body.
- WebSocket updates are best-effort and ephemeral. A reconnect always fills gaps by querying history after the last contiguous sequence. The server does not promise durable notification delivery in M3.

The exact wire states and permission/error rules are in [community and messaging v1](../protocols/community-messaging-v1.md).

## 7. Local client storage and trust

The vault stores the 32-byte identity entropy encrypted under a local passphrase; it does not store a server password. The recovery phrase can restore the same entropy and remains exportable independently. Vault format and crypto parameters are in [client local storage v1](client-local-storage-v1.md).

Desktop stores the encrypted vault and cache under the OS user's application-data directory with owner-only permissions where supported. The web app stores the same portable vault bytes in origin-scoped browser storage and stores cache entries in IndexedDB. Web origin changes do not transfer browser storage automatically; users may export/import the encrypted vault.

The client caches bounded recent messages for offline reading. Cache scope is `(server_id, user_id, channel_id)`. It marks cached content stale while offline, applies server-updated messages/tombstones on reconnect, and supports clearing all cached data. The cache is encrypted with a key derived from the unlocked identity material as specified in local-storage v1.

Wails embeds local frontend assets and grants no remote origin access to filesystem APIs. The web build must be loaded from a client origin the user trusts. The web host does not receive session tokens or API payloads; the browser connects to the selected Acord server directly.

## 8. Persistence and lifecycle

The existing versioned SQLite migration 1 remains immutable. Migration 2 adds the singleton community, channels, memberships, avatars and messages, preserving all existing users/profile values. Account registration, default membership and optional avatar are atomic. Message creation and sequence increment are atomic. Profile/avatar replacement and delete are atomic. The exact tables, constraints, indexes and restart behavior are in [community storage v1](community-storage-sqlite-v1.md).

Sessions, challenges, WebSocket tickets and live subscriber state are memory-only. Restart loses none of the durable account/profile/community/channel/message/avatar data but invalidates active sessions and all outstanding tickets/challenges. SQLite backups include avatars and messages; the existing `VACUUM INTO` backup operation remains valid.

## 9. Required specifications and implementation order

1. [Client/server API v1](../protocols/client-server-api-v1.md): JSON/HTTP, authentication/session, CORS, WebSocket ticketing, errors and limits.
2. [Community and messaging v1](../protocols/community-messaging-v1.md): membership, channels, message ordering, edit/delete, history and live updates.
3. [Avatar API v1](../protocols/avatar-api-v1.md): upload/normalization/read/cache contract.
4. [Client local storage v1](client-local-storage-v1.md): vault and cache formats/lifecycle.
5. [Community storage SQLite v1](community-storage-sqlite-v1.md): migration 2 and transaction contract.
6. [Server client API deployment v1](server-client-api-v1.md): config v3, listener, TLS proxy and operator owner command.

Implement in that order after the Wails/Go-WASM feasibility spike. Add shared fixtures before wiring each endpoint. Keep each server feature behind application interfaces and each external boundary documented before implementation.

## 10. Explicit non-goals and limitations

- A web client host can alter the code served to web users. The official host is convenient but not required; desktop bundles its own code.
- TLS protects client/server transport but does not hide messages from the community server. Community messages are not E2E encrypted.
- Offline cache is read-only. Offline writes and conflict resolution are outside M3. Milestone 5 hardens synchronous federation and message-history recovery; durable federation queues are deferred under [ADR-008](../decisions/ADR-008-milestone-5-synchronous-hardening.md).
- The account root key is shared across devices and has no per-device revocation. Desktop and web sessions are separate server sessions for the same identity.
- No federation, DMs, presence, attachments, message history revisions, full moderation or global discovery are part of M3.
