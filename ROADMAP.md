# Acord Development Roadmap

**Status:** Milestones 0–2 complete; Milestone 2 delivers the backend identity/storage foundation. Milestone 3 adds the usable client and its API, key custody and avatar flow.
**Principle:** Build the core network, base protocols, user identity and a usable client prototype first; then harden reliability, operations and platform support.

This order prioritizes an end-to-end single-server user journey followed by a small, working two-server journey. It avoids building the entire decentralized ecosystem before there is a usable prototype. Each phase should end with a working, testable increment.

## Milestone 0 — Repository and engineering foundation

**Goal:** Make the project safe and consistent to develop, including with multiple AI agents.

Work:
- Establish the repository, Go module, formatting/linting/test commands and CI.
- Add the architecture, protocol catalogue, ADR process, `AGENTS.md`, status tracking and TiddlyWiki documentation structure.
- Define error conventions, logging rules, configuration conventions, ID/time conventions and supported build targets.
- Record decisions that must be fixed before implementation in ADRs; leave unsettled choices explicitly open.

Exit criteria:
- A clean checkout has documented build/test instructions.
- CI runs formatting checks, static checks and tests.
- An agent can identify the canonical specification for each subsystem.

## Milestone 1 — Server process and network-node foundation

**Goal:** Establish the smallest independently operable Acord server and prove that two local server nodes can find and communicate with one another.

Work:
- Create a server executable with configuration loading, structured logging, graceful shutdown, health/readiness reporting and clear startup errors.
- Introduce the network adapter around Go libp2p (selected in ADR-001); validate the adapter through a prototype.
- Implement the language- and transport-independent contract in `docs/protocols/server-identity-and-handshake-v1.md`; publish language-neutral conformance vectors as part of implementation.
- Implement the CLI/configuration/process contract in `docs/architecture/server-process-v1.md`, the encrypted key format in `docs/architecture/server-keystore-v1.md`, and the local health API in `docs/protocols/server-health-api-v1.md`.
- Establish a logical application `server_id` and a verifiable association with the networking peer identity. Do not conflate `server_id` and libp2p `PeerID`.
- Implement a minimal authenticated peer handshake and capability/version exchange.
- Support local development endpoints and explicitly configured bootstrap peers. Do not require a public DHT or central service for the first two-node test.
- Keep the transport adapter independent from application protocol payloads.

Exit criteria (complete for the documented Linux development profile):
- [x] Two local nodes can start, authenticate each other, exchange the v1 probe request/response and shut down cleanly.
- [x] Invalid peer identity, unsupported protocol version, malformed input, timeout and disconnect cases are tested.
- [x] Server identity remains stable when a network endpoint changes.

Not included yet: production NAT traversal, public relays, Tor, I2P, DHT discovery or a global directory.

## Milestone 2 — User identity and minimum persistence

**Goal:** Add only the durable data and identity foundations needed for a usable prototype.

Work:
- [x] Use the accepted SQLite prototype profile in ADR-005 and implement its versioned account migration.
- [x] Define stable IDs, timestamp semantics, ownership and the migration contract for local accounts and profiles; extend persistence for communities/messages with the Milestone 3 application slice.
- [x] Specify user identity derivation, key ownership, proof of control, recovery and local account semantics in the accepted [identity v1 contract](docs/protocols/user-identity-v1.md); use its conformance vectors and do not invent cryptography.
- [x] Specify the minimum SQLite schema, migration, transaction and backup contract in [user storage v1](docs/architecture/user-storage-sqlite-v1.md).
- [x] Implement the in-process user identity creation/recovery, registration, authentication and profile lookup core; a remote client API remains a Milestone 3 protocol boundary.
- Keep database-specific types behind storage adapters; defer generalized repository abstractions until a real use case needs them.

Exit criteria:
- [x] A local server can initialize its database and restart without losing registered identities or profiles.
- [x] User identity creation returns the recovery phrase to the caller, and the private key is held by the caller in memory; the server never receives or stores user private keys or recovery phrases. Durable client key storage is Milestone 3 work.
- [x] Identity creation, registration and authentication have implementation-independent specs and focused tests.

Milestone 2 does not require a user-facing client, remote account API, session tokens or avatar transfer. The avatar profile field remains unset until its Milestone 3 API and storage behavior are specified. The project owner's scope decision and audit are recorded in [the completion review](docs/development/MILESTONE-2-COMPLETION-REVIEW.md).

## Milestone 3 — Usable single-server client prototype

**Detailed plan, accepted decisions and proposed contracts:** [Milestone 3 plan](docs/development/MILESTONE-3-PLAN.md), [system design](docs/architecture/milestone-3-system-design.md), and [ADR-006](docs/decisions/ADR-006-go-desktop-and-web-client.md). The target is a Wails v3 Linux desktop client and self-hostable web build sharing a Discord-inspired frontend; client API traffic goes directly to selected Acord servers without a central runtime service. The API, messaging, avatar, local storage, SQLite migration and deployment specs are written and linked from the plan.

**Goal:** Deliver the first end-to-end Acord application on one server.

Work:
- Specify the client/server registration, authentication, session, avatar, community, channel and messaging protocols before implementing their network boundaries.
- Implement client-side key import/recovery and a local-passphrase encrypted vault; keep recovery material out of server requests and logs.
- Implement remote registration/login and session lifecycle, connecting the client to the Milestone 2 in-process identity/account core.
- Implement avatar upload, validation, normalized storage and profile serving within the limits in identity v1.
- Implement a local community, channels, basic membership and the minimum permissions needed for safe operation.
- Implement persistent message creation, editing/deletion, history retrieval, pagination and a simple live-update path; cache recent history locally for offline reading.
- Validate the selected Wails v3 desktop shell and shared web frontend through a small Linux feasibility prototype.
- Build the minimal usable desktop and web clients to register/sign in, select a community/channel, read history and send messages.
- Include basic message editing/deletion in the text conversation slice; defer advanced roles and elaborate moderation.

Exit criteria:
- Two users can register on one server and exchange persistent channel messages through the client.
- The core user journey works after server and client restart.
- Tests cover the end-to-end journey and essential authorization/input rejection.

This is the first user-facing prototype. Do not delay it for global discovery, Tor/I2P, multi-device support or production operations.

## Milestone 4 — Networked two-server prototype

**Goal:** Prove that the base protocols and user experience work across independently operated servers.

**Detailed plan and implementation contracts:** [Milestone 4 plan](docs/development/MILESTONE-4-PLAN.md), [ADR-007](docs/decisions/ADR-007-milestone-4-peer-mesh-and-profile-policy.md), [server descriptor](docs/protocols/server-descriptor-v1.md), [federation](docs/protocols/federation-v1.md), [cross-server membership](docs/protocols/cross-server-membership-v1.md), and [federated community client API](docs/protocols/federated-community-v1.md).

Work:
- Implement the specified server descriptor, bounded transitive peer-exchange mesh, federation, cross-server membership and community-message contracts.
- Use operator-supplied seed peers only for initial reachability; verify introduced descriptors and apply local policy before bounded automatic dialing. Do not require a public DHT or central service.
- Connect two server instances and let a user keep one home identity while joining and participating in a community hosted by the other server.
- Extend the client to connect to the community server while preserving home-server identity ownership.
- Show each message author's profile avatar in the conversation; clicking the author's name or avatar opens their profile details, including when that user belongs to another server.
- Keep initial federation behavior intentionally small; document delivery and availability limitations instead of implying production reliability.

Exit criteria:
- Three independent servers demonstrate transitive peer exchange; two independently operated servers authenticate and exchange the signed descriptor and public home-profile data needed by the client journey.
- A user from Server A can join a community on Server B and send/read messages there using the same identity.
- The whole journey is reproducible locally without public internet services.

## Milestone 5 — Robustness and production foundations

**Goal:** Harden the working networked prototype before expanding its feature surface.

Work:
- Harden existing synchronous federation and client/community recovery across malformed input, replay, duplicates, timeout, disconnect and restart; preserve v1 retry limits and wire behavior.
- Verify message mutation idempotency, event deduplication and history catch-up across uncertain responses and reconnects. Community message content stays at its community host.
- Add resource quotas, abuse controls, monitoring, backup/restore and documented upgrade/recovery procedures.
- Run load and fault-injection tests; assess supported platforms and add implementations deliberately.
- Review security and privacy assumptions, logs, retention and operational exposure.

Milestone 5 does not add a durable federation queue or copy community message content to home servers. Durable delivery is deferred until a specific event class and delivery requirement are approved; see [ADR-008](docs/decisions/ADR-008-milestone-5-synchronous-hardening.md) and the [Milestone 5 robustness specification](docs/development/MILESTONE-5-ROBUSTNESS-SPEC.md).

Exit criteria:
- Temporary failures in the existing synchronous request and message paths do not silently lose or duplicate committed prototype state; retry and history recovery are tested. No server-to-server at-least-once queue guarantee is claimed.
- Operators can back up, restore, upgrade and monitor a server using documented procedures.
- Resource limits and supported-platform boundaries are explicit and verified.

## Milestone 6 — Direct messages and persistent notifications

**Goal:** Add offline-capable private messaging and notification delivery through users' home servers.

Work:
- Select an established end-to-end encryption design before implementing message envelopes. Do not invent a custom cryptographic protocol.
- Implement home-server inboxes for encrypted DM envelopes and persistent notification references.
- Define multi-device, key rotation, device revocation, retention and recovery behavior.

Exit criteria:
- An offline recipient can retrieve a delivered encrypted message later.
- Intermediary servers do not need plaintext DM content under the selected design.
- Retries do not create duplicate visible notifications.

## Milestone 7 — Decentralized discovery and resilient reachability

**Goal:** Make servers discoverable and reachable under real-world network conditions without a mandatory central directory.

Work:
- Add multiple bootstrap sources and evaluate DHT-based discovery if its trust and abuse model is justified; Milestone 4 already specifies signed descriptors and bounded peer exchange.
- Add NAT traversal and relay fallback with explicit route policy.
- Ensure forbidden transports are never selected as fallback.

Exit criteria:
- New nodes can join through more than one bootstrap source.
- Direct failure falls back only to routes permitted by both sides.
- No single discovery provider is authoritative or required for established peers.

## Milestone 8 — Optional privacy transports

**Goal:** Add Tor and I2P connectivity without overstating anonymity or treating transports as interchangeable.

Work:
- Design separate Tor and I2P connectors; do not assume they are native libp2p transports without evidence.
- Test route selection and forbidden-route behavior.
- Document metadata still visible to authenticated application servers.

Exit criteria:
- Supported Tor/I2P configurations pass documented integration tests.
- Restricted-route policies never fall back to forbidden clearnet routes.
- User-facing privacy claims match tested behavior.

## Milestone 9 — Portability and ecosystem maturity

**Goal:** Make identity continuity and independent operation dependable across server moves and releases.

Work:
- Implement signed home-server location records and migration sequencing.
- Design data export/import for profiles, devices, inboxes and notifications.
- Keep old-server forwarding optional; it is never an authority or migration prerequisite.
- Complete compatibility exercises, operational guides and remaining backup/recovery work.

Exit criteria:
- A user can move home servers without changing identity, within documented data-portability limits.
- Recovery works when the old server is unavailable.
- Independent operators can deploy and upgrade using published documentation.

## Cross-cutting work in every milestone

Every milestone still requires protocol specifications before implementation crosses a communication boundary, essential security/privacy review, focused tests, documentation and an updated status. Prototype milestones prioritize a working end-to-end user journey; broad reliability, scale, operational and platform hardening is concentrated in Milestone 5.

## Explicitly defer until justified

Do not make these prerequisites for the working networked prototype:

- A global DHT or universal directory.
- Blockchain or global reputation consensus.
- Full Tor and I2P integration.
- Complex multi-server history replication.
- Microservice deployment.
- A large plugin ecosystem.
- Multiple identity linking and selective-disclosure features.

These may be useful later, but their design and operational cost should be justified by tested requirements.
