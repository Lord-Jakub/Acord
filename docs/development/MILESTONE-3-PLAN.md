# Milestone 3 Plan — Usable Single-Server Client

**Status:** Proposed plan; owner decisions in Section 8 are open.
**Goal:** Two people can create or recover a user identity, register/login to one Acord server, join its initial community, and exchange persistent channel messages through a usable client.

## 1. Scope

Milestone 3 turns the Milestone 2 in-process identity/account core into a working single-server product. It includes a client, remote client/server boundary, client-side key custody, community/channel membership, persistent text messages and live updates.

In scope:

- Account registration, login, logout, session expiry and basic profile changes.
- Local identity creation/recovery and encrypted durable client key storage.
- Avatar upload, server normalization, storage and retrieval within the existing identity v1 limits.
- One community per Acord server for the prototype, with channels and local membership.
- Persistent text messages, bounded history pages and live delivery while connected.
- An operator-configurable secure client/API listener and local development setup.

Out of scope: federation, multi-server membership, direct messages, E2E encryption, file attachments, message edits/deletes, advanced roles/moderation, presence, reliable offline event queues and production-scale hardening. Robust federation queues and broad operational hardening remain Milestone 5 work.

## 2. User journey and exit criteria

1. A user opens the client, enters a server address and verifies the server identity shown by its signed challenge.
2. The user creates a new identity and saves the recovery phrase, or imports an existing phrase.
3. The client protects the identity locally, registers a server-local username/profile, and can authenticate without sending a password or private key to the server.
4. On reconnect, the user unlocks/reuses the local identity, signs in, and reaches the server's community and channels.
5. Two users can send text messages, receive live updates, and retrieve history after disconnecting.
6. User profile/avatar changes persist. Server and client restarts preserve account, profile, community, channel and message data; a server restart may invalidate sessions and require sign-in again.

Completion requires the journey above on one local server, focused tests for invalid auth/authorization/input, protocol conformance vectors shared by Go and client code, and documented setup/backup behavior. No public internet service is required for local end-to-end verification.

## 3. Systems to implement

### Client

- Server selection and server-ID confirmation before identity proofs are signed.
- Identity create/import/recovery, recovery-phrase confirmation, local unlock and explicit logout/lock.
- Registration/login/profile screens, including avatar selection and upload.
- Community/channel list, paginated history, text composer, connection state and live message updates.
- A local vault adapter that encrypts the root key at rest and never puts keys or recovery words in application logs, analytics or server requests.

The Go `internal/useridentity` protocol behavior must be ported or wrapped for the selected client runtime. Whichever route is chosen must reproduce the published user-identity v1 derivation and signature vectors byte-for-byte. Do not fork protocol semantics in the UI.

### Server application and API

- A versioned HTTP/JSON API for registration challenge/completion, login challenge/completion, logout/session status, current profile, profile update, avatar upload/read, community/channel listing, message send and paginated history.
- A WebSocket live-update endpoint for authenticated message delivery. On reconnect, clients resume from the history cursor; WebSocket delivery is ephemeral in this milestone.
- Authentication middleware that resolves a session to an account principal; authorization checks before profile, channel and message mutations.
- Request size limits, registration/login rate limits, origin policy, generic login errors and structured semantic errors from the accepted identity contract.
- Graceful server startup/shutdown integration without changing the existing peer protocol or loopback-only operator health API.

Use the Go standard `net/http` server unless the implementation demonstrates a concrete need for a routing framework. A WebSocket dependency is required; `coder/websocket` is a candidate because it integrates with `net/http` and contexts, subject to dependency review and integration tests.

### Persistence and application model

Add versioned SQLite migrations for:

- One local community per server, community metadata and channels.
- Membership linking local user IDs to the community, with the minimum permission state needed to read/send messages and perform initial setup.
- Messages with stable IDs, author IDs, channel-local monotonic sequence, server timestamps and bounded plain-text content.
- Session records only if the selected session design requires persistence; the proposed simplest behavior is process-local sessions invalidated on server restart.
- Normalized avatar bytes and their metadata. A SQLite media table is the prototype default so account changes and backup snapshots remain transactionally consistent; revisit only if measured database growth warrants a filesystem adapter.

Message creation allocates the channel sequence and persists the message in one transaction. History is ordered by that sequence and paginated with an opaque cursor. A client treats live events as hints and can fill gaps from history; durable cross-restart queues and delivery acknowledgements are deferred.

### Client distribution and transport

The client needs a secure context for browser cryptography and persistent browser storage. Remote deployments must use HTTPS/WSS; local development may use loopback. The server challenge binds the cryptographic server identity, while TLS protects the connection. Do not describe the signed challenge as transport encryption.

The browser client should be distributed independently of arbitrary home servers so a server operator cannot silently replace the JavaScript application with code that exports users' keys. If the owner selects a server-hosted client instead, the UI must state clearly that users trust that server operator with the code running in their browser. The independent-client option needs an explicit CORS/API-origin design and local install/development workflow.

## 4. Proposed tools

These are recommendations for the feasibility spike, not accepted dependencies yet:

| Area | Proposed tool | Reason / constraint |
|---|---|---|
| Server | Existing Go toolchain, `net/http`, existing SQLite adapter | Fits the current modular monolith and avoids a second server runtime. |
| WebSocket | `coder/websocket` candidate | Small Go API integrated with `net/http`; still requires version/license/security review. |
| Client | TypeScript + Svelte + Vite as a static browser app | Keeps the client separate from server internals; TypeScript vectors and browser automation fit the UI. No SSR is needed for an identity-bearing client. |
| Identity primitives | First test browser WebCrypto; compare vetted `@noble/curves` and `@scure/bip39` packages for cross-browser Ed25519/BIP-39 | Browser Ed25519 availability differs; identity v1 fixtures are the acceptance gate. Do not write cryptographic primitives. |
| Local vault | IndexedDB encrypted vault for browser target; use an established KDF and AEAD through reviewed APIs/libraries | Never persist a plaintext root key. Vault passphrase is local-only and is distinct from the BIP-39 passphrase, which remains empty in identity v1. |
| Tests | Go unit/storage/API tests, shared JSON vectors, browser component tests and Playwright end-to-end tests | Verify both protocol parity and the full two-user journey on a local server. |
| Build/dependencies | npm with a committed lockfile; pin Node and Go versions in setup/CI | Keep the first client build reproducible without adding a separate package-manager ecosystem. |

The feasibility spike should test supported browsers, Ed25519/BIP-39 vector parity, secure-context behavior, encrypted IndexedDB persistence and HTTP/WebSocket connectivity before the framework/dependency choices are recorded in an ADR.

## 5. Protocol documents required before implementation

The existing identity v1 contract fixes key derivation and registration/login proof bytes but explicitly leaves the transport binding open. Write and review these canonical specs before relying on network behavior:

1. **Client/server account API v1:** endpoints, JSON schemas/encodings, authentication challenge exchange, session/logout model, CORS/origin policy, errors, rate/size limits, replay behavior and compatibility.
2. **Client key vault v1:** encrypted record format, KDF/AEAD and parameters, random salt/nonce handling, unlock/failure behavior, import/export/recovery UX and local deletion semantics.
3. **Community and messaging v1:** community bootstrap/ownership, channel and membership state, permissions, message ID/sequence, plain-text limits, pagination cursor, authorization, idempotency and reconnect behavior.
4. **Avatar binding v1:** upload/read request, MIME sniffing and decode/re-encode behavior, storage reference, replacement/deletion, caching and size/resource limits. Preserve image limits already in `user-identity-v1.md`.
5. **Operations/config update:** public client/API listener and TLS/reverse-proxy expectations, origins, limits, and static client serving/distribution mode.

Update the protocol catalogue and linked TiddlyWiki entries as these specs are accepted. Add vectors and local conformance tests for observable behavior.

## 6. Implementation sequence

1. Resolve Section 8 choices. Create ADRs for client trust/distribution, framework and local key storage/session choices as needed.
2. Run a small client feasibility spike against identity vectors and browser storage. Do not build the complete UI during this step.
3. Specify and review the client/server API and client key vault before their implementation.
4. Add community/channel/membership/message data models, SQLite migrations and application service tests.
5. Add HTTP account/session endpoints and the WebSocket endpoint; verify authentication, authorization, limits and failure mapping.
6. Add avatar storage and API following the already accepted media limits.
7. Build the client account journey and conversation UI; connect it to one local server.
8. Verify two users, restart recovery, reconnect/history fill, profile/avatar persistence, and invalid/unauthorized requests; update operator setup and status docs.

## 7. Recommended defaults

- One community per server, provisioned during first-run server setup, with a default `general` text channel.
- Open registration remains the local development default; server operators can configure it closed as in config v2.
- Successful registration automatically becomes a member of that server's local community.
- Initial permissions are community owner/admin, member, and read/send; no custom roles or moderation UI.
- Plain-text messages only, with a documented finite limit; no attachments, editing or deletion.
- In-memory sessions: random opaque credentials, logout revokes, server restart invalidates all sessions. Client reauthenticates using the locally unlocked identity.
- The client app is distributed independently of home servers; remote server APIs require HTTPS/WSS and permit only documented client origins.
- Store normalized avatars in SQLite for the prototype; media maximum remains 1 MiB after normalization.

These are defaults for owner review, not silently accepted protocol requirements.

## 8. Owner decisions required

1. **Client form and trust boundary:** Approve an independently distributed browser/PWA client (recommended) that connects to arbitrary Acord servers, or prefer a native desktop client. Should each home server be allowed to serve its own client UI? That is simplest to deploy, but means the operator controls the JavaScript executing with access to the user's local identity.
2. **Initial device scope:** Should the first usable client target desktop browsers only, or must mobile browsers be a supported target in Milestone 3? Recommendation: desktop browsers first, responsive layout, with mobile compatibility tested but no platform-specific keychain promises.
3. **Local key unlock:** Approve a mandatory local vault passphrase protecting the encrypted browser vault, with recovery phrase shown only at identity creation/import (recommended), or require an OS keychain/native credential integration? This is separate from any server account password, which remains excluded.
4. **Community onboarding:** Approve one server-owned community with a `general` channel, registration auto-joining, and server operator as initial owner/admin (recommended), or choose a different creation/ownership flow?
5. **MVP chat boundary:** Approve plain text only, no attachments/edit/delete/DM, plus a finite message-length limit selected in the spec (recommended), or specify any must-have feature now?
6. **Session behavior:** Approve sessions invalidated on server restart and client re-login from the unlocked key (recommended), or require sessions to survive server restart / remain signed in for a defined time?

## 9. External technical references

- [Go `net/http` package](https://pkg.go.dev/net/http)
- [Svelte overview](https://svelte.dev/docs/svelte/overview)
- [Vite TypeScript support](https://vite.dev/guide/features#typescript)
- [Web Crypto API and secure-context requirement](https://developer.mozilla.org/en-US/docs/Web/API/Web_Crypto_API)
- [noble-curves](https://github.com/paulmillr/noble-curves) and [scure-bip39](https://github.com/paulmillr/scure-bip39) candidate implementations
- [coder/websocket](https://github.com/coder/websocket) candidate Go WebSocket library
