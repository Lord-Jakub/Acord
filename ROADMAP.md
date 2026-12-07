# Acord Development Roadmap

**Status:** Active implementation order; Milestone 0 foundation is established
**Principle:** Build a reliable single-server foundation first, deliver a usable local messaging application, then add federation and advanced decentralization incrementally.

This order intentionally avoids building the entire decentralized ecosystem before there is a tested server, persistent data model, identity lifecycle and basic application. Each phase should end with a working, testable increment.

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

Exit criteria:
- Two local nodes can start, authenticate each other, exchange a test request/response and shut down cleanly.
- Invalid peer identity, unsupported protocol version, malformed input, timeout and disconnect cases are tested.
- Server identity remains stable when a network endpoint changes.

Not included yet: production NAT traversal, public relays, Tor, I2P, DHT discovery or a global directory.

## Milestone 2 — Persistence and user-data foundation

**Goal:** Establish durable, migratable storage before adding user-facing features.

Work:
- Compare SQLite and PostgreSQL for the initial deployment profile; decide through an ADR. SQLite is a reasonable local/small-installation candidate and PostgreSQL a candidate for larger installations, but neither is fixed by the source architecture.
- Define repository interfaces for identity records, server configuration, community state, messages and event queues as the relevant phases arrive.
- Implement versioned schema migrations, transactions, indexes, backup/restore guidance and test fixtures.
- Define stable application IDs, timestamp semantics, retention boundaries and ownership of each data category.
- Keep database-specific types out of domain and protocol packages.

Exit criteria:
- The server can initialize an empty database and migrate it deterministically.
- Storage integration tests cover CRUD, constraints, transaction rollback, restart persistence and migration paths.
- A disposable test database can be created and removed safely by automated tests.

## Milestone 3 — Cryptographic identities and local registration

**Goal:** Users can register with one server while retaining control of an identity that is not defined by a username or network address.

Work:
- Specify identity ID derivation/representation, key ownership, signing inputs, key rotation, revocation and recovery before implementation. Cryptographic algorithms remain an explicit decision.
- Implement identity creation/import using reviewed cryptographic libraries and safe key storage boundaries.
- Implement local user registration, home-server assignment, local username/profile and identity-to-account mapping.
- Implement signed server attestations for claims such as registration status. Clearly distinguish what an attestation proves from subjective reputation or trust.
- Add device-registration concepts only to the extent required by the first client; do not silently assume one device per user forever.

Exit criteria:
- A user can create or import an identity, register with a local server, authenticate, retrieve their profile and prove control of the identity.
- Invalid signatures, duplicate registration, key loss/rotation cases defined by the spec and unauthorized profile changes are tested.
- Server records do not become the source of truth for the user's private key.

## Milestone 4 — Single-server community model

**Goal:** One server can host a usable community before federation is introduced.

Work:
- Implement the server's own community, channels, memberships, local profiles, roles and permissions.
- Add basic moderation actions and authorization checks.
- Define community message ownership and retention policy.
- Implement an application service layer independent from storage and network adapters.

Exit criteria:
- A registered user can create or join the local community, view channels and perform only permitted actions.
- Permission tests cover allowed and denied operations.
- Community state survives restart.

## Milestone 5 — Basic messaging application (single-server MVP)

**Goal:** Deliver the first practical Acord application: a user can sign in, browse channels and exchange persistent messages on one server.

Work:
- Implement message creation, retrieval, pagination and channel-scoped ordering.
- Implement a synchronization cursor so a reconnecting client requests only messages after its last confirmed position.
- Add live delivery over a suitable client-facing connection. Keep the mechanism replaceable and do not confuse it with server-to-server federation.
- Implement basic editing/deletion events only after their authorization and history semantics are specified.
- Build the minimal client experience needed to register/sign in, select a community/channel, read history and send messages.
- Keep the client framework choice open until a small native/browser feasibility prototype has been assessed.

Exit criteria:
- Two local users can exchange messages in a channel.
- Messages remain available after server/client restart according to the retention policy.
- A disconnected client can reconnect and synchronize missed messages without downloading the entire history.
- End-to-end tests cover registration through message exchange and reconnect synchronization.

**This is the first major product milestone.** Do not delay it until DHT discovery, Tor/I2P integration or full federation exists.

## Milestone 6 — Federation foundation

**Goal:** Two independently operated servers can authenticate and exchange application events.

Work:
- Specify and implement server descriptors, server authentication, protocol version negotiation and capability negotiation.
- Implement a minimal server-to-server federation envelope and reliable delivery queue.
- Start with explicitly configured peers or exchanged descriptors. Add signed descriptor validation and expiry.
- Implement server-side address resolution using local cache first and verified signed location records next. Keep global decentralized discovery as a later fallback.
- Add event IDs, idempotency, acknowledgements, retry limits, expiry and deduplication.

Exit criteria:
- Two servers can exchange authenticated, versioned events.
- Duplicate delivery is harmless; unacknowledged events retry; invalid signatures and expired descriptors are rejected.
- Federation continues to operate without permanent all-to-all connections.

## Milestone 7 — Cross-server membership and community access

**Goal:** A user registered on one home server can join a community hosted by another server without creating a second global identity.

Work:
- Implement membership request/accept/reject/leave/revoke flows.
- Verify identity control and, where requested by policy, home-server attestations.
- Store local membership records and local display names on the community server.
- Resolve the member's home server for notifications and account-related requests.
- Implement bans, allowlists and server-origin policy checks.

Exit criteria:
- A user from Server A can join a community on Server B with the same identity.
- Community moderation does not grant Server B control over the user's global identity or home-server inbox.
- Membership state and policy decisions are auditable and tested.

## Milestone 8 — Federated community messaging and synchronization

**Goal:** Users can participate in remote communities with reliable message delivery and history synchronization.

Work:
- Connect the client to the community server for community messages, rather than routing every community message through the home server.
- Implement remote-user session authorization, live delivery, per-channel cursors, pagination and retention behavior.
- Define how a client authenticates to a community while preserving home-server identity ownership.
- Add server-side resource limits and abuse controls for federated traffic.

Exit criteria:
- Users homed on different servers can exchange messages in the same remote community.
- Offline clients can retrieve missed messages according to the community server's history policy.
- Home servers do not need to store a full copy of every community's history.

## Milestone 9 — Direct messages and persistent notifications

**Goal:** Provide offline-capable private messaging and notification delivery through users' home servers.

Work:
- Finalize an established end-to-end encryption design; study Signal-style session designs and MLS for relevant group use cases. Do not invent a custom cryptographic protocol.
- Implement home-server inboxes that persist encrypted DM envelopes for offline recipients.
- Implement durable notification events for mentions/replies, including event IDs, deduplication, acknowledgements and retry behavior.
- Keep community message storage on the community server; home servers store notification references/events rather than duplicating full history without a defined need.
- Add multi-device, key rotation, device revocation and recovery design as explicit security work.

Exit criteria:
- A message can be accepted by the recipient's home server while the recipient is offline and retrieved later.
- Intermediary servers do not need plaintext DM content under the selected encryption design.
- Notification retries do not create duplicate visible notifications.

## Milestone 10 — Decentralized discovery and resilient reachability

**Goal:** Servers can be discovered and reached under real-world network conditions without a mandatory central directory or fixed public IP.

Work:
- Implement decentralized discovery, potentially using a Kademlia-based DHT after its trust, abuse and availability model is specified.
- Support multiple independently operated bootstrap nodes.
- Add NAT traversal and relay fallback; test behavior where direct connections are impossible.
- Add endpoint updates, descriptor sequence numbers, expiry and stale-record handling.
- Add route selection that respects the intersection of sender and destination allow/deny policies.

Exit criteria:
- A new node can join through more than one bootstrap source.
- Direct connection failure can fall back only to a route permitted by both sides' policies.
- No single discovery node is authoritative or required for established peers to continue communicating.

## Milestone 11 — Tor, I2P and privacy hardening

**Goal:** Add optional privacy-network connectivity without pretending all transports are interchangeable.

Work:
- Design and test separate Tor and I2P connectors/adapters; do not assume they are native libp2p transports without implementation evidence.
- Verify route-policy behavior, route failure and fallback restrictions.
- Document metadata that remains visible to authenticated application servers.
- Review logging, telemetry, presence, identity correlation and retention.

Exit criteria:
- Tor/I2P routes pass documented integration tests in supported configurations.
- A Tor-only or I2P-only policy never falls back to forbidden clearnet routes.
- User-facing documentation accurately describes what transport privacy does and does not protect.

## Milestone 12 — Portability, operations and ecosystem maturity

**Goal:** Make identity continuity, server administration and independent operation dependable.

Work:
- Implement signed home-server location records and migration sequencing.
- Design data export/import for profile, device registrations, inbox and notifications.
- Add old-server forwarding as an optional convenience, never as an authority or migration prerequisite.
- Complete backup/restore, monitoring, rate limits, quotas, administrative tooling and operational guides.
- Run security reviews, interoperability testing and compatibility exercises across releases.

Exit criteria:
- A user can move home servers without changing identity, subject to the documented data-portability limits.
- Recovery behavior is tested, including old-server unavailability.
- An independent operator can deploy, back up, upgrade and monitor a server from the published documentation.

## Cross-cutting work in every milestone

Security review, tests, observability, documentation, accessibility, compatibility and resource limits are not end-of-project chores. Each milestone must update its relevant architecture/protocol documents, TiddlyWiki entries, tests and status notes.

## Explicitly defer until justified

Do not make these prerequisites for the first single-server MVP:

- A global DHT or universal directory.
- Blockchain or global reputation consensus.
- Full Tor and I2P integration.
- Complex multi-server history replication.
- Microservice deployment.
- A large plugin ecosystem.
- Multiple identity linking and selective-disclosure features.

These may be useful later, but their design and operational cost should be justified by tested requirements.
