# Milestone 3 Plan — Usable Single-Server Client

**Status:** Owner-approved product plan; implementation is complete for the single-server vertical slice. Wails v3.1.0 is pinned; the shared Svelte client and Go identity WebAssembly build are working on Linux. The browser journey is verified in headless Chromium; interactive Wails journey verification remains. See [development status](STATUS.md).
**Goal:** Two people can create or recover a user identity, register/login to one Acord server, join its initial community, and exchange persistent channel messages through a usable client.

**Visual direction:** The client UI should be strongly inspired by Discord's familiar navigation and conversation layout: a server/community rail, channel list, central message timeline and composer, with profile/member details where useful. Use Acord's own name, icons, colors and assets; do not copy Discord branding or artwork.

## 1. Scope

Milestone 3 turns the Milestone 2 in-process identity/account core into a working single-server product. It includes a standalone desktop client and web app sharing the same frontend, remote client/server boundary, client-side key custody, community/channel membership, persistent text messages with edit/delete and live updates. The client generates and uses identity keys locally, connects directly to the chosen server, and caches recently viewed data locally for offline reading; the server remains authoritative and offline message sending is deferred.

In scope:

- Account registration, login, logout, session expiry and basic profile changes.
- Local identity creation/recovery and encrypted durable client key storage.
- Avatar upload, server normalization, storage and retrieval within the existing identity v1 limits.
- One community per Acord server for the prototype, with channels and local membership.
- Persistent text messages, bounded history pages and live delivery while connected.
- Local cache of recent community/channel metadata and fetched messages for offline reading; server is the source of truth and reconnect refreshes from its cursor.
- An operator-configurable secure client/API listener and local development setup.

At runtime both clients communicate only with Acord servers selected by the user. They must not depend on a central login, discovery, telemetry, push-notification or application-hosting service. The desktop app bundles its frontend assets and does not fetch executable UI code from the home server. The web app is a static build that anyone can host; the project owner will also operate the official web client. Static hosting delivers the application code only: the web app connects directly to the selected Acord server for API/WebSocket traffic and does not proxy through the official host. Users trust the origin serving web-client code with the code that runs locally; the standalone desktop app avoids that remote-code trust.

Out of scope: federation, multi-server membership, direct messages, E2E encryption, file attachments, advanced roles/moderation, presence, reliable offline event queues and production-scale hardening. Broad operational hardening remains Milestone 5 work. Durable federation queues are deferred under [ADR-008](../decisions/ADR-008-milestone-5-synchronous-hardening.md) until a concrete event class requires them.

## 2. User journey and exit criteria

1. A user installs and opens the desktop app, enters a server address and verifies the server identity shown by its signed challenge.
2. The user creates a new identity and saves the recovery phrase, or imports an existing phrase.
3. The client protects the identity locally, registers a server-local username/profile, and can authenticate without sending a password or private key to the server.
4. On reconnect, the user unlocks/reuses the local identity, signs in, and reaches the server's community and channels.
5. Two users can send, edit and delete text messages, receive live updates, and retrieve history after disconnecting.
6. User profile/avatar changes persist. Server and client restarts preserve account, profile, community, channel and message data. The client can still show its cached recent history offline; sending requires the server connection. A server restart may invalidate sessions and require sign-in again.

Completion requires the journey above in both the standalone Linux desktop app and static web app against one local server, focused tests for invalid auth/authorization/input and edit/delete permissions, protocol conformance vectors shared by Go and client code, and documented setup/backup behavior. No public internet service is required for local end-to-end verification.

## 3. Systems to implement

### Client

- Server selection and server-ID confirmation before identity proofs are signed.
- Identity create/import/recovery, recovery-phrase confirmation, local passphrase unlock and explicit logout/lock.
- Registration/login/profile screens, including avatar selection and upload.
- Community/channel list, paginated history, text composer, connection state and live message updates.
- Discord-inspired app shell and conversation ergonomics, adapted to Acord's server/community model and kept usable at desktop window sizes.
- A local cache for recent server data so users can browse recently fetched history without a connection; queued/offline sending is out of scope.
- A local vault adapter that encrypts the root key at rest and never puts keys or recovery words in application logs, analytics or server requests.

The Go `internal/useridentity` protocol behavior must be reused or ported for the selected client runtime. Whichever route is chosen must reproduce the published user-identity v1 derivation and signature vectors byte-for-byte. A shared Go core (native for desktop, WebAssembly for web) is a feasibility option; a TypeScript implementation with the same conformance vectors is the fallback. Do not fork protocol semantics in the UI. Vault encryption uses the local passphrase and an established KDF/AEAD; it is separate from identity v1's empty BIP-39 passphrase and never sends the passphrase to a server.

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

The desktop shell bundles static frontend assets and opens them locally. Both clients connect to a server address entered by the user; remote deployments must use HTTPS/WSS and local development may use loopback. The server challenge binds the cryptographic server identity, while TLS protects the connection. Do not describe the signed challenge as transport encryption. The web build needs a secure browser context and an explicit CORS/origin policy.

Do not load remote HTML, scripts or other executable client assets from a home server. The desktop bundle is the trusted client code. Limit desktop bridge permissions to the local app origin, apply a restrictive Content Security Policy, and expose only the minimum app filesystem/network commands. A web client must be loaded from a client origin the user trusts; self-hosting is supported, and no central Acord service is required to use either client.

## 4. Proposed tools

The owner selected Wails v3 and a shared Svelte/TypeScript/Vite frontend. Other dependencies below remain candidates pending review and the feasibility spike:

| Area | Proposed tool | Reason / constraint |
|---|---|---|
| Server | Existing Go toolchain, `net/http`, existing SQLite adapter | Fits the current modular monolith and avoids a second server runtime. |
| WebSocket | `coder/websocket` candidate | Small Go API integrated with `net/http`; still requires version/license/security review. |
| Desktop shell | Wails v3 (selected) | Keeps the desktop application host and bindings in Go and embeds static frontend assets; adds an OS WebView requirement. Pin an exact stable release and test Linux packaging. |
| Client UI | TypeScript + Svelte + Vite as a static single-page frontend (selected) | Build once for Wails desktop and as a self-hostable web app. No SSR or remotely loaded home-server assets. |
| Identity primitives | Reuse Go `internal/useridentity` natively and test compiling the core to WebAssembly; TypeScript libraries are fallback | Shared protocol vectors are the acceptance gate. Do not write cryptographic primitives. |
| Local vault | Encrypted file in desktop app's private data directory and encrypted browser storage for web, unlocked by local passphrase; share a specified vault format if practical | Never persist a plaintext root key. Vault passphrase is local-only and distinct from the empty BIP-39 passphrase in identity v1. |
| Local cache | SQLite for desktop and IndexedDB for web, with a bounded recent-history cache | Enables offline reading without changing server authority; no offline send queue in M3. |
| Tests | Go unit/storage/API tests, shared JSON vectors, frontend tests and desktop/web end-to-end tests | Verify protocol parity and both clients' two-user journey against a local server. |
| Build/dependencies | Go/Wails CLI plus npm with a committed lockfile for frontend; pin Go, Wails and Node versions in setup/CI | Reproducible Linux desktop package and static web build; no runtime package-manager or central service dependency. |

The feasibility spike should test Wails v3 local asset embedding, Linux WebView prerequisites and packaging, Go identity core compilation for both native and WebAssembly, encrypted vault persistence, restrictive webview permissions/CSP, and shared frontend behavior in Wails and a normal browser. Wails v3 uses a Go backend with a web frontend and OS WebView, which allows the frontend to be reused in a browser build ([Wails architecture](https://wails.io/quick-start/why-wails/), [Wails v3 release](https://wails.io/blog/wails-v3-released/)). It reached v3.0 in October 2026 and v2 is now maintenance-only, so pin a stable release and validate it rather than adopting nightly builds ([release policy](https://wails.io/contributing/release-policy/)).

## 5. Canonical Milestone 3 contracts

The following implementation-agnostic v1 contracts define the shipped behavior. Changes to wire behavior require updating the canonical spec first.

1. [Client/server API v1](../protocols/client-server-api-v1.md): closed JSON schemas, routes, challenge/session lifecycle, CORS, WebSocket ticketing, errors, rate/size limits and compatibility.
2. [Community and messaging v1](../protocols/community-messaging-v1.md): singleton community, membership/roles, channel constraints, permissions, ordering, idempotency, history, edit/delete and ephemeral event recovery.
3. [Avatar API v1](../protocols/avatar-api-v1.md): accepted image formats, validation/normalization, atomic replacement and cache behavior.
4. [Client local storage v1](../architecture/client-local-storage-v1.md): passphrase-encrypted portable vault, recovery/import/export, encrypted cache and local threat boundaries.
5. [Community SQLite storage v1](../architecture/community-storage-sqlite-v1.md): migration 2 schema, constraints, transactions, retention and backup.
6. [Server client API deployment v1](../architecture/server-client-api-v1.md): config v3, listener/TLS proxy, CORS origins and local owner-claim command.

Add shared fixtures and conformance tests as each contract is implemented. No additional product decision is currently required. The Wails/identity feasibility spike and dependency review are engineering gates.

## 6. Implementation sequence

1. Run a small Wails v3 feasibility spike on Linux; test native Go and WebAssembly identity-vector parity and the same frontend in desktop and web builds. Do not build the complete UI during this step.
2. Record the Wails version pin, identity runtime choice and Linux packaging prerequisites in ADR-006 after the spike.
3. Implement community/storage application rules and migration 2 with fixtures and transactional tests.
4. Implement HTTP account/session/profile endpoints; validate identity vectors and security/error semantics. **Complete.**
5. Implement avatar upload/normalization and WebSocket tickets/events. **Complete.**
6. Build the shared Discord-inspired frontend and local vault/cache; package Linux desktop and static web artifacts. **Complete.**
7. Verify the interactive two-user journey in both clients, including restart recovery, reconnect/history fill, offline cached reads and profile/avatar persistence. API/storage tests and the headless Chromium browser journey pass; Wails UI verification remains.

## 7. Recommended defaults

- One community per server, provisioned during first-run server setup, with a default `general` text channel.
- Open registration remains the local development default; server operators can configure it closed as in config v2.
- Successful registration automatically becomes a member of that server's local community.
- Initial permissions are community owner/admin and member; no custom roles or moderation UI.
- Plain-text messages only, with edit/delete; no attachments or DMs. The owner-approved edit/delete policy is listed below.
- In-memory sessions: random opaque credentials, logout revokes, server restart invalidates all sessions. Client reauthenticates using the locally unlocked identity.
- Desktop client assets are bundled independently of home servers; runtime connects only to user-selected Acord servers. Remote APIs require HTTPS/WSS.
- Store normalized avatars in SQLite for the prototype; media maximum remains 1 MiB after normalization.
- Message size is configurable per server, defaults to 1 MiB, and has a 16 MiB hard protocol ceiling (owner-approved).
- Authors may edit/delete their own messages; community owners/admins may delete any message; no edit-history UI. Deletion keeps a tombstone after clearing body content (owner-approved).

The project owner has accepted the product and client distribution decisions below. Remaining steps are technical validation and protocol specification, not unresolved product choices.

## 8. Project-owner decisions

### Accepted by the project owner

1. **Client direction:** Standalone desktop app and web app are both included. Both communicate with user-selected Acord servers without requiring a central Acord service.
2. **Desktop framework:** Use Wails v3 with a shared Svelte/TypeScript/Vite frontend. Keep the desktop shell and server in Go. Validate a pinned stable Wails v3 release with a Linux feasibility spike.
3. **Device scope:** Desktop is the target; mobile is not a Milestone 3 requirement. Linux is the initial supported OS.
4. **Web distribution and trust:** Anyone may host the static web client, and the project owner will provide the official web client. The host serves frontend files only; the client talks directly to the Acord server selected by the user. Web users trust their chosen hosting origin to provide the client code. The locally bundled desktop app is the option for users who want to control the client code and communicate only with servers directly.
5. **Key unlock:** Protect the local identity vault with a local passphrase.
6. **Community onboarding:** One server-owned community, default `general` channel, registration auto-joins, server operator is initial owner/admin.
7. **Messages:** Text, edit and delete are in scope; defer other message features. Message size is server-configurable, with a 1 MiB default and 16 MiB hard ceiling. Authors may edit/delete their own messages, owners/admins may delete any message, there is no edit history, and deletion clears the body but keeps a tombstone.
8. **Sessions:** In-memory sessions; a server restart requires login again.
9. **Visual direction:** Strongly Discord-inspired navigation and conversation layout, with original Acord branding and assets.

No additional product decisions are required before implementation. The proposed wire, storage and resource-limit contracts are linked in Section 5; technical feasibility and dependency choices must be verified during the spike and implementation review.

## 9. External technical references

- [Go `net/http` package](https://pkg.go.dev/net/http)
- [Wails v3 architecture](https://wails.io/quick-start/why-wails/), [release announcement](https://wails.io/blog/wails-v3-released/) and [release policy](https://wails.io/contributing/release-policy/)
- [Svelte overview](https://svelte.dev/docs/svelte/overview)
- [Vite TypeScript support](https://vite.dev/guide/features#typescript)
- [Web Crypto API and secure-context requirement](https://developer.mozilla.org/en-US/docs/Web/API/Web_Crypto_API)
- [noble-curves](https://github.com/paulmillr/noble-curves) and [scure-bip39](https://github.com/paulmillr/scure-bip39) candidate implementations
- [coder/websocket](https://github.com/coder/websocket) candidate Go WebSocket library
