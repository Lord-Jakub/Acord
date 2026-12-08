# Milestone 3 Plan — Usable Single-Server Client

**Status:** Proposed plan; owner product decisions are recorded in Section 8. Linux is the initial target; desktop framework and web distribution details are subject to a short feasibility spike.
**Goal:** Two people can create or recover a user identity, register/login to one Acord server, join its initial community, and exchange persistent channel messages through a usable client.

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

At runtime both clients communicate only with Acord servers selected by the user. They must not depend on a central login, discovery, telemetry, push-notification or application-hosting service. The desktop app bundles its frontend assets and does not fetch executable UI code from the home server. The web app is a static build that can be self-hosted; an optional public hosting location is not required by the protocol or client runtime.

Out of scope: federation, multi-server membership, direct messages, E2E encryption, file attachments, advanced roles/moderation, presence, reliable offline event queues and production-scale hardening. Robust federation queues and broad operational hardening remain Milestone 5 work.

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

These are recommendations for the feasibility spike, not accepted dependencies yet:

| Area | Proposed tool | Reason / constraint |
|---|---|---|
| Server | Existing Go toolchain, `net/http`, existing SQLite adapter | Fits the current modular monolith and avoids a second server runtime. |
| WebSocket | `coder/websocket` candidate | Small Go API integrated with `net/http`; still requires version/license/security review. |
| Desktop shell | Wails v3 candidate | Keeps the desktop application host and bindings in Go and embeds static frontend assets; adds an OS WebView requirement. Pin an exact release and test Linux packaging. |
| Client UI | TypeScript + Svelte + Vite as a static single-page frontend | Build once for Wails desktop and as a self-hostable web app. No SSR or remotely loaded home-server assets. |
| Identity primitives | Reuse Go `internal/useridentity` natively and test compiling the core to WebAssembly; TypeScript libraries are fallback | Shared protocol vectors are the acceptance gate. Do not write cryptographic primitives. |
| Local vault | Encrypted file in desktop app's private data directory and encrypted browser storage for web, unlocked by local passphrase; share a specified vault format if practical | Never persist a plaintext root key. Vault passphrase is local-only and distinct from the empty BIP-39 passphrase in identity v1. |
| Local cache | SQLite for desktop and IndexedDB for web, with a bounded recent-history cache | Enables offline reading without changing server authority; no offline send queue in M3. |
| Tests | Go unit/storage/API tests, shared JSON vectors, frontend tests and desktop/web end-to-end tests | Verify protocol parity and both clients' two-user journey against a local server. |
| Build/dependencies | Go/Wails CLI plus npm with a committed lockfile for frontend; pin Go, Wails and Node versions in setup/CI | Reproducible Linux desktop package and static web build; no runtime package-manager or central service dependency. |

The feasibility spike should test Wails v3 local asset embedding, Linux WebView prerequisites and packaging, Go identity core compilation for both native and WebAssembly, encrypted vault persistence, restrictive webview permissions/CSP, and shared frontend behavior in Wails and a normal browser. Record the framework choice in an ADR after the spike. Wails v3 uses a Go backend with a web frontend and OS WebView, which allows the frontend to be reused in a browser build ([Wails architecture](https://wails.io/quick-start/why-wails/), [Wails v3 release](https://wails.io/blog/wails-v3-released/)). It reached v3.0 in October 2026 and v2 is now maintenance-only, so keep the prototype pinned and review release stability rather than adopting nightly builds ([release policy](https://wails.io/contributing/release-policy/)). If “stay with Go” means Go-only UI code, Fyne is an alternative and supports browser delivery, but uses its own widget UI model instead of sharing a conventional Svelte web UI ([Fyne](https://fyne.io/), [Fyne web app](https://docs.fyne.io/started/webapp/)).

## 5. Protocol documents required before implementation

The existing identity v1 contract fixes key derivation and registration/login proof bytes but explicitly leaves the transport binding open. Write and review these canonical specs before relying on network behavior:

1. **Client/server account API v1:** endpoints, JSON schemas/encodings, authentication challenge exchange, session/logout model, CORS/origin policy, errors, rate/size limits, replay behavior and compatibility.
2. **Client local storage v1:** encrypted vault format and KDF/AEAD, import/export/recovery behavior, plus bounded cache contents, eviction and server/user scoping.
3. **Community and messaging v1:** community bootstrap/ownership, channel and membership state, permissions, message ID/sequence, edit/delete authorization and tombstone semantics, plain-text limits, pagination cursor, reconnect behavior and cache refresh.
4. **Avatar binding v1:** upload/read request, MIME sniffing and decode/re-encode behavior, storage reference, replacement/deletion, caching and size/resource limits. Preserve image limits already in `user-identity-v1.md`.
5. **Operations/config update:** public client/API listener and TLS/reverse-proxy expectations, origins, limits, and static client serving/distribution mode.

Update the protocol catalogue and linked TiddlyWiki entries as these specs are accepted. Add vectors and local conformance tests for observable behavior.

## 6. Implementation sequence

1. Run a small Wails v3 feasibility spike on Linux; test native Go and WebAssembly identity-vector parity and the same frontend in desktop and web builds. Do not build the complete UI during this step.
2. Record the shell, UI and client-core implementation choice in an ADR, including the version pin and Linux packaging prerequisites.
3. Specify and review the client/server API and client key vault before their implementation.
4. Add community/channel/membership/message data models, SQLite migrations and application service tests.
5. Add HTTP account/session endpoints and the WebSocket endpoint; verify authentication, authorization, limits and failure mapping.
6. Add avatar storage and API following the already accepted media limits.
7. Build the shared frontend; package it as a standalone Linux desktop app and a self-hostable web app.
8. Verify two users on both clients, restart recovery, reconnect/history fill, offline cached reads, profile/avatar persistence, edit/delete permissions and invalid/unauthorized requests; update operator setup and status docs.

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

The project owner has accepted the product defaults below; remaining tool/distribution details follow.

## 8. Owner decisions and remaining choices

### Accepted by the project owner

1. **Client direction:** Standalone desktop app and web app are both included. Both communicate with user-selected Acord servers without requiring a central Acord service.
2. **Device scope:** Desktop is the target; mobile is not a Milestone 3 requirement. Linux is the initial supported OS.
3. **Key unlock:** Protect the local identity vault with a local passphrase.
4. **Community onboarding:** One server-owned community, default `general` channel, registration auto-joins, server operator is initial owner/admin.
5. **Messages:** Text, edit and delete are in scope; defer other message features. Message size is server-configurable; owner accepted the proposed 1 MiB default and 16 MiB hard ceiling. Owner approved authors editing/deleting their own messages, owners/admins deleting any message, no edit history, and body-clearing tombstones.
6. **Sessions:** In-memory sessions; a server restart requires login again.

### Still needs owner input

1. **Desktop shell:** The strongest Go fit is Wails v3 with a Svelte/TypeScript/Vite UI shared by desktop and web. The desktop host, native identity core and server remain Go; web UI and presentation use TypeScript. Do you want the client UI itself to be Go-only? If so, Fyne is the alternative, with a different UI toolkit and browser build. Wails v3 was released in October 2026; the feasibility spike should pin and validate a stable release before adoption.
2. **Web distribution:** Proposed default is a self-hostable static build; no official central host is required. The user must trust the origin serving the web client code. Home servers should not serve executable client files because they could alter code that handles identity keys. Is this distribution/trust model acceptable?

## 9. External technical references

- [Go `net/http` package](https://pkg.go.dev/net/http)
- [Wails v3 architecture](https://wails.io/quick-start/why-wails/), [release announcement](https://wails.io/blog/wails-v3-released/) and [release policy](https://wails.io/contributing/release-policy/)
- [Svelte overview](https://svelte.dev/docs/svelte/overview)
- [Vite TypeScript support](https://vite.dev/guide/features#typescript)
- [Web Crypto API and secure-context requirement](https://developer.mozilla.org/en-US/docs/Web/API/Web_Crypto_API)
- [noble-curves](https://github.com/paulmillr/noble-curves) and [scure-bip39](https://github.com/paulmillr/scure-bip39) candidate implementations
- [coder/websocket](https://github.com/coder/websocket) candidate Go WebSocket library
