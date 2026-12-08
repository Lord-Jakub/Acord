# Milestone 3 Plan — Usable Single-Server Client

**Status:** Proposed plan; product scope decisions from the owner are recorded in Section 8. Desktop shell, supported OS targets, web target timing and message mutation policy remain open.
**Goal:** Two people can create or recover a user identity, register/login to one Acord server, join its initial community, and exchange persistent channel messages through a usable client.

## 1. Scope

Milestone 3 turns the Milestone 2 in-process identity/account core into a working single-server product. It includes a standalone desktop client, remote client/server boundary, client-side key custody, community/channel membership, persistent text messages with edit/delete and live updates. A web app may reuse the UI later, but it is not required for the first M3 release.

In scope:

- Account registration, login, logout, session expiry and basic profile changes.
- Local identity creation/recovery and encrypted durable client key storage.
- Avatar upload, server normalization, storage and retrieval within the existing identity v1 limits.
- One community per Acord server for the prototype, with channels and local membership.
- Persistent text messages, bounded history pages and live delivery while connected.
- An operator-configurable secure client/API listener and local development setup.

At runtime the desktop client communicates only with Acord servers selected by the user. It must not depend on a central login, discovery, telemetry, push-notification or application-hosting service. A web client may be produced from the same frontend later; the desktop app bundles its own frontend assets and does not fetch executable UI code from the home server.

Out of scope: federation, multi-server membership, direct messages, E2E encryption, file attachments, advanced roles/moderation, presence, reliable offline event queues and production-scale hardening. Robust federation queues and broad operational hardening remain Milestone 5 work.

## 2. User journey and exit criteria

1. A user installs and opens the desktop app, enters a server address and verifies the server identity shown by its signed challenge.
2. The user creates a new identity and saves the recovery phrase, or imports an existing phrase.
3. The client protects the identity locally, registers a server-local username/profile, and can authenticate without sending a password or private key to the server.
4. On reconnect, the user unlocks/reuses the local identity, signs in, and reaches the server's community and channels.
5. Two users can send, edit and delete text messages, receive live updates, and retrieve history after disconnecting.
6. User profile/avatar changes persist. Server and client restarts preserve account, profile, community, channel and message data; a server restart may invalidate sessions and require sign-in again.

Completion requires the journey above on one local server, focused tests for invalid auth/authorization/input and edit/delete permissions, protocol conformance vectors shared by Go and client code, and documented setup/backup behavior. No public internet service is required for local end-to-end verification.

## 3. Systems to implement

### Client

- Server selection and server-ID confirmation before identity proofs are signed.
- Identity create/import/recovery, recovery-phrase confirmation, local passphrase unlock and explicit logout/lock.
- Registration/login/profile screens, including avatar selection and upload.
- Community/channel list, paginated history, text composer, connection state and live message updates.
- A local vault adapter that encrypts the root key at rest and never puts keys or recovery words in application logs, analytics or server requests.

The Go `internal/useridentity` protocol behavior must be ported or wrapped for the selected client runtime. Whichever route is chosen must reproduce the published user-identity v1 derivation and signature vectors byte-for-byte. Do not fork protocol semantics in the UI. Vault encryption uses the local passphrase and an established KDF/AEAD; it is separate from identity v1's empty BIP-39 passphrase and never sends the passphrase to a server.

### Server application and API

- A versioned HTTP/JSON API for registration challenge/completion, login challenge/completion, logout/session status, current profile, profile update, avatar upload/read, community/channel listing, message send and paginated history.
- A WebSocket live-update endpoint for authenticated message delivery and message edit/delete events. On reconnect, clients resume from the history cursor; WebSocket delivery is ephemeral in this milestone.
- Authentication middleware that resolves a session to an account principal; authorization checks before profile, channel and message mutations.
- Request size limits, registration/login rate limits, origin policy, generic login errors and structured semantic errors from the accepted identity contract.
- Graceful server startup/shutdown integration without changing the existing peer protocol or loopback-only operator health API.

Use the Go standard `net/http` server unless the implementation demonstrates a concrete need for a routing framework. A WebSocket dependency is required; `coder/websocket` is a candidate because it integrates with `net/http` and contexts, subject to dependency review and integration tests.

### Persistence and application model

Add versioned SQLite migrations for:

- One local community per server, community metadata and channels.
- Membership linking local user IDs to the community, with the minimum permission state needed to read/send messages and perform initial setup.
- Messages with stable IDs, author IDs, channel-local monotonic sequence, server timestamps, edit timestamps and bounded plain-text content. Deletion leaves a tombstone without the original content so history and live clients can show a deletion state.
- Session records only if the selected session design requires persistence; the proposed simplest behavior is process-local sessions invalidated on server restart.
- Normalized avatar bytes and their metadata. A SQLite media table is the prototype default so account changes and backup snapshots remain transactionally consistent; revisit only if measured database growth warrants a filesystem adapter.

Message creation allocates the channel sequence and persists the message in one transaction. History is ordered by that sequence and paginated with an opaque cursor. A client treats live events as hints and can fill gaps from history; durable cross-restart queues and delivery acknowledgements are deferred.

The server configures a UTF-8 message body limit in bytes. True unbounded messages are not allowed because protocol inputs and resource use must remain bounded. Recommended prototype defaults are 1 MiB per message and a hard protocol ceiling of 16 MiB; operators may configure a lower value or raise the setting only up to the hard ceiling.

### Client distribution and transport

The desktop shell bundles static frontend assets and opens them locally. It connects to a server address entered by the user; remote deployments must use HTTPS/WSS and local development may use loopback. The server challenge binds the cryptographic server identity, while TLS protects the connection. Do not describe the signed challenge as transport encryption. Any future web build needs a secure browser context and an explicit CORS/origin policy.

Do not load remote HTML, scripts or other executable client assets from a home server. The desktop bundle is the trusted client code. Limit Tauri capabilities to the local app origin, apply a restrictive Content Security Policy, and expose only the minimum app filesystem/network commands. No central Acord service is needed to launch or use the app.

## 4. Proposed tools

These are recommendations for the feasibility spike, not accepted dependencies yet:

| Area | Proposed tool | Reason / constraint |
|---|---|---|
| Server | Existing Go toolchain, `net/http`, existing SQLite adapter | Fits the current modular monolith and avoids a second server runtime. |
| WebSocket | `coder/websocket` candidate | Small Go API integrated with `net/http`; still requires version/license/security review. |
| Desktop shell | Tauri 2 | Bundles frontend assets as a desktop app and can target Linux, macOS and Windows. It adds Rust and platform WebView prerequisites; assess each target before promising packages. |
| Client UI | TypeScript + Svelte + Vite as a static single-page frontend bundled into Tauri | Shares web technologies without requiring a hosted frontend or central service. No SSR or remotely loaded app assets. |
| Identity primitives | First test browser WebCrypto; compare vetted `@noble/curves` and `@scure/bip39` packages for cross-browser Ed25519/BIP-39 | Browser Ed25519 availability differs; identity v1 fixtures are the acceptance gate. Do not write cryptographic primitives. |
| Local vault | Encrypted file in the app's private data directory, unlocked by local passphrase; select KDF/AEAD through a reviewed spec | Never persist a plaintext root key. Vault passphrase is local-only and distinct from the empty BIP-39 passphrase in identity v1. |
| Tests | Go unit/storage/API tests, shared JSON vectors, frontend tests and Tauri desktop end-to-end tests | Verify protocol parity and the full two-user journey on a local server. |
| Build/dependencies | Cargo for the Tauri shell and npm with a committed lockfile for the frontend; pin Rust, Node and Go versions in setup/CI | Reproducible standalone packages without a runtime package-manager or central service dependency. |

The feasibility spike should test Tauri's local asset model, target OS prerequisites, Ed25519/BIP-39 vector parity, encrypted vault persistence, restrictive capabilities/CSP and HTTP/WebSocket connectivity before framework/dependency choices are recorded in an ADR. Tauri documents bundled frontend assets and recommends Vite for SPA frameworks; its capability documentation warns about granting local-system access to remote origins ([frontend configuration](https://v2.tauri.app/start/frontend/), [capabilities](https://v2.tauri.app/reference/acl/capability/), [CSP](https://v2.tauri.app/security/csp/)).

## 5. Protocol documents required before implementation

The existing identity v1 contract fixes key derivation and registration/login proof bytes but explicitly leaves the transport binding open. Write and review these canonical specs before relying on network behavior:

1. **Client/server account API v1:** endpoints, JSON schemas/encodings, authentication challenge exchange, session/logout model, CORS/origin policy, errors, rate/size limits, replay behavior and compatibility.
2. **Client key vault v1:** encrypted record format, KDF/AEAD and parameters, random salt/nonce handling, unlock/failure behavior, import/export/recovery UX and local deletion semantics.
3. **Community and messaging v1:** community bootstrap/ownership, channel and membership state, permissions, message ID/sequence, plain-text limits, pagination cursor, authorization, idempotency and reconnect behavior.
4. **Avatar binding v1:** upload/read request, MIME sniffing and decode/re-encode behavior, storage reference, replacement/deletion, caching and size/resource limits. Preserve image limits already in `user-identity-v1.md`.
5. **Operations/config update:** public client/API listener and TLS/reverse-proxy expectations, origins, limits, and static client serving/distribution mode.

Update the protocol catalogue and linked TiddlyWiki entries as these specs are accepted. Add vectors and local conformance tests for observable behavior.

## 6. Implementation sequence

1. Resolve Section 8 choices. Create ADRs for desktop shell/distribution, target OS, local key storage and message mutation policy as needed.
2. Run a small desktop feasibility spike against identity vectors, local encrypted file storage and the supported OS target(s). Do not build the complete UI during this step.
3. Specify and review the client/server API and client key vault before their implementation.
4. Add community/channel/membership/message data models, SQLite migrations and application service tests.
5. Add HTTP account/session endpoints and the WebSocket endpoint; verify authentication, authorization, limits and failure mapping.
6. Add avatar storage and API following the already accepted media limits.
7. Build and package the standalone desktop client account journey and conversation UI; connect it to one local server.
8. Verify two users, restart recovery, reconnect/history fill, profile/avatar persistence, edit/delete permissions and invalid/unauthorized requests; update operator setup and status docs.

## 7. Recommended defaults

- One community per server, provisioned during first-run server setup, with a default `general` text channel.
- Open registration remains the local development default; server operators can configure it closed as in config v2.
- Successful registration automatically becomes a member of that server's local community.
- Initial permissions are community owner/admin and member; no custom roles or moderation UI.
- Plain-text messages only, with edit/delete; no attachments or DMs. Default edit/delete policy is proposed below.
- In-memory sessions: random opaque credentials, logout revokes, server restart invalidates all sessions. Client reauthenticates using the locally unlocked identity.
- Desktop client assets are bundled independently of home servers; runtime connects only to user-selected Acord servers. Remote APIs require HTTPS/WSS.
- Store normalized avatars in SQLite for the prototype; media maximum remains 1 MiB after normalization.
- Message size is configurable per server, defaults to 1 MiB, and has a 16 MiB hard protocol ceiling.
- Authors may edit/delete their own messages; community owners/admins may delete any message; no edit-history UI. Deletion keeps a tombstone after clearing body content.

The project owner has accepted the defaults for client form, target device class, key unlock, community onboarding, message feature set and session behavior; the remaining open choices follow.

## 8. Owner decisions and remaining choices

### Accepted by the project owner

1. **Client direction:** Desktop app first; it should run standalone and communicate with user-selected Acord servers without requiring a central Acord service. A web app is acceptable but not required for the first release.
2. **Device scope:** Desktop is the target; mobile is not a Milestone 3 requirement.
3. **Key unlock:** Protect the local identity vault with a local passphrase.
4. **Community onboarding:** One server-owned community, default `general` channel, registration auto-joins, server operator is initial owner/admin.
5. **Messages:** Text, edit and delete are in scope; defer other message features.
6. **Sessions:** In-memory sessions; a server restart requires login again.

### Still needs owner input

1. **Desktop shell:** Approve Tauri 2 with a locally bundled Svelte/TypeScript/Vite frontend (recommended), or choose another shell such as Wails/Electron. Tauri adds Rust and platform WebView prerequisites, but its local-asset desktop model fits the standalone/no-central-service requirement.
2. **Desktop OS release targets:** Linux only for the first prototype, or include Windows and macOS packages too? The server is currently exercised on Linux; Tauri has separate platform prerequisites and packaging for each target.
3. **Web app timing:** Keep a web build as a later optional target, or require it alongside desktop in Milestone 3? Recommendation: desktop release first, keep the frontend browser-compatible, add web only after the desktop journey works.
4. **Edit/delete policy:** Approve authors editing/deleting their own messages, owners/admins deleting any message, no edit-history UI, and deletion tombstones with the body cleared (recommended), or choose different permissions/history behavior.
5. **Message-size limit:** Approve a 1 MiB default with server-configurable lower/higher values up to a 16 MiB hard protocol ceiling (recommended), or specify preferred byte limits. Truly unlimited message bodies are not safe to accept; all network/storage inputs need a finite cap.

## 9. External technical references

- [Go `net/http` package](https://pkg.go.dev/net/http)
- [Tauri frontend configuration](https://v2.tauri.app/start/frontend/), [prerequisites](https://v2.tauri.app/start/prerequisites/) and [distribution](https://v2.tauri.app/distribute/)
- [Svelte overview](https://svelte.dev/docs/svelte/overview)
- [Vite TypeScript support](https://vite.dev/guide/features#typescript)
- [Web Crypto API and secure-context requirement](https://developer.mozilla.org/en-US/docs/Web/API/Web_Crypto_API)
- [noble-curves](https://github.com/paulmillr/noble-curves) and [scure-bip39](https://github.com/paulmillr/scure-bip39) candidate implementations
- [coder/websocket](https://github.com/coder/websocket) candidate Go WebSocket library
