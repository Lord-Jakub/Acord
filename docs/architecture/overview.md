# Acord — Project Description and Architecture

**Status:** Preliminary architecture baseline  
**Version:** 0.1  
**Scope:** Product concept, system responsibilities, logical components and architectural constraints

## 1. Project description

Acord (formal project name **A³cord**) is a decentralized, federated communication platform inspired primarily by Discord. Its purpose is to let people operate independent community servers that communicate with one another without relying on a single organization for identity, hosting, discovery or network control.

Each Acord server is one logical community, one network node, a registration provider for its own users and a storage provider for their server-hosted account data and private inboxes. A person can register with one home server and join communities hosted by other servers without creating a new global identity for every community.

The platform is intended to support:

- Independently operated servers and communities.
- Portable cryptographic user identities.
- Server-issued attestations about local registration.
- Cross-server community membership and moderation.
- Community channels, message history and live delivery.
- Persistent offline direct-message inboxes and notifications.
- Decentralized server discovery and dynamic endpoint updates.
- Direct and relayed networking, with optional Tor and I2P connectivity.
- Browser and native desktop clients, sharing as much application logic as practical.

This is a preliminary design. It is a basis for detailed specifications and ADRs, not a complete implementation contract.

## 2. Fundamental separation: identity, address and transport

These three concepts must never be conflated:

1. **Identity:** which user or server is being referred to, and which cryptographic key proves control.
2. **Address:** which logical home server currently provides a user's persistent service.
3. **Transport:** how a client or server reaches an endpoint (direct connection, relay, Tor, I2P or another supported route).

A username, IP address, relay route or libp2p Peer ID is not a user's global identity. A user's identity should remain stable when their username, home server or network route changes.

## 3. Fundamental entities

| Entity | Meaning | Authority / ownership |
|---|---|---|
| User | A human participant | The person controls their identity keys; a server stores local account data |
| User identity | Stable cryptographic identity identifier | Controlled by the holder of the private key |
| Device | A client installation or device credential associated with an identity | User-controlled; exact model is open |
| Home server | The one server currently providing the user's registration and persistent inbox | Stores account data and issues its own attestations; does not own the identity |
| Server | Independently operated logical node and community | Operator controls its server key and local service |
| Community | Social space hosted by one server | Community server controls community state and moderation |
| Membership | A user's participation in a community | The community server maintains the membership record |
| Attestation | Signed claim issued by a server about an identity | Issuer is responsible for its claim; verifier decides whether to trust it |
| Peer | A network participant identified by the network layer | Network identity is associated with, but distinct from, application server identity |
| Endpoint | Current route/address used to reach a peer | May change; it is not the stable server identity |
| Relay | Node forwarding traffic between peers | Forwards traffic; should not need application plaintext |

A user has exactly one home server at a time. This does not prevent the user from belonging to many other communities.

## 4. Server responsibilities

A server combines several logical roles:

- **Community host:** channels, permissions, moderation and community message history for its own community.
- **Registration provider:** local user account, local username and home-server relationship for users registered there.
- **Persistent user-data provider:** user profile data, device records as designed, inbox envelopes and notification events.
- **Network node:** server identity, network peer, endpoints and federation connections.
- **Federation participant:** authenticates other servers and exchanges protocol events.

The implementation may run these roles in one server process and one deployment unit at first. The logical boundaries should remain explicit so they can be tested and evolved independently.

## 5. User identity and home-server model

A user controls a cryptographic identity. Other participants verify signed statements using its public key. The accepted Milestone 2 identity derivation, recovery, proof-of-control and account profile are specified in [`user-identity-v1.md`](../protocols/user-identity-v1.md) and [ADR-004](../decisions/ADR-004-user-identity-and-account-model.md). V1 uses one shared root key across devices and has no per-device revocation or root-key succession. The server identity and first peer handshake remain separately specified in [`server-identity-and-handshake-v1.md`](../protocols/server-identity-and-handshake-v1.md).

A home server:

- Registers the identity and maps it to a local account.
- Manages the user's server-specific username and profile.
- Stores persistent user data and direct-message inbox envelopes.
- Stores notification events for later retrieval.
- Issues signed attestations about its own registration records.
- Provides an endpoint at which other servers can deliver user-directed events.

A server attestation may say that an identity is registered, registered since a date or currently in good standing under that server's policy. It does not prove that the user is honest, trustworthy or a unique human. Each community decides which issuers or claims it accepts.

The same identity may have different local display names in different communities. A local username is not the global ID.

## 6. Community membership and moderation

A user joining a remote community authenticates control of their identity. The community may verify a home-server attestation according to its own admission policy. The community server then creates its own membership record and local profile.

The remote community does not become the user's home server and does not gain authority over the user's global identity or private inbox.

Milestone 4 binds that journey to a separate API v2 session scoped to one community. The user proves root-key control directly to the community server; that server fetches a nonce-bound signed profile from the verified home descriptor and persists membership/profile together. Community message history, edits and tombstones remain at the community host. See the [cross-server membership contract](../protocols/cross-server-membership-v1.md) and [federated community contract](../protocols/federated-community-v1.md).

Each community independently controls:

- Membership admission and removal.
- Local roles and channel permissions.
- Usernames/display names within the community. Milestone 4 uses a verified home-server profile snapshot without community-specific overrides; this can be expanded by a later contract.
- Individual identity bans and allowlists.
- Home-server-based policy, if desired.
- Moderation and retention rules.

There is no required global reputation authority.

## 7. Community messages versus direct messages

These are separate subsystems with different data ownership and delivery requirements.

### Community messages

The community server is authoritative for its channels and message history. Clients connect to that community server to read and send messages. The server stores messages and relevant metadata according to its retention policy. Clients synchronize missed content using per-channel cursors or an equivalent well-specified mechanism.

The user's home server does not need a full copy of every community's history. A community server may maintain temporary presence for active sessions, subject to privacy policy.

### Direct messages

Direct messages are routed through the sender's and recipient's home servers to support offline delivery. The recipient's home server stores an encrypted message envelope until the recipient retrieves it. The selected end-to-end encryption design must use established, reviewed mechanisms; no custom cryptographic messaging scheme should be invented.

### Notifications

The community server knows that a mention or reply happened. It creates a notification event and sends it to the relevant user's home server. The home server validates, deduplicates and persists the event until retrieval. A notification normally references the original community message rather than copying the whole message history.

## 8. Network and federation architecture

The selected networking library is Go libp2p (see [ADR-001](../decisions/ADR-001-go-and-libp2p.md)). The Milestone 1 prototype at `internal/adapters/network/libp2p` uses authenticated libp2p streams over explicitly enabled TCP only. It does not enable discovery, relay or NAT mapping. Acord must not treat libp2p's available capabilities as guarantees of reachability, anonymity or end-to-end encryption.

The application defines its own versioned protocols above the network layer. Network transport and application protocol are separate:

```text
Client application
  ├─ Identity and account features
  ├─ Community and messaging features
  └─ Client network adapters

Acord server process
  ├─ Identity and registration
  ├─ Community and membership
  ├─ Community messaging
  ├─ Direct-message inbox and notifications
  ├─ Federation protocol handlers
  ├─ Application services and domain logic
  ├─ Storage adapters
  └─ Network adapters
       ├─ Direct peer connections
       ├─ Relay connections
       ├─ Optional Tor connector
       └─ Optional I2P connector
```

A logical `server_id` should be cryptographically stable. A libp2p Peer ID is a networking identity and must be explicitly associated with the application server identity; they are not interchangeable.

Servers need not maintain permanent connections to every other server. Connections may be established on demand and retained according to local policy.

## 9. Discovery and endpoint updates

A server publishes the v1 signed descriptor defined in [`server-descriptor-v1.md`](../protocols/server-descriptor-v1.md), containing its stable server ID, current endpoints, capabilities, sequence and validity. Milestone 4 peers exchange descriptors over authenticated connections; DHT publication and lookup remain later design work.

Resolution should prefer local information:

1. Check the local cache.
2. Try the cached endpoint if it is still valid.
3. Verify a signed update from the cached/previous server if available.
4. Update the cache only after validation.
5. Use decentralized discovery when local resolution fails.

A DHT (potentially Kademlia-based), multiple bootstrap nodes and independent directories are candidates. No one bootstrap node or directory should be a permanent authority. Human-readable aliases may be offered as conveniences, not as fundamental identities. Blockchain is not currently justified by the requirements.

Home-server migration is authorized by a signed identity-location record with a monotonic sequence. Old-server forwarding may accelerate discovery but must remain optional; the old server cannot veto a valid migration. Data migration is separate from changing the location record.

## 10. Transport selection and privacy

Users and servers may express allowed, preferred and forbidden routes. The permitted route set is the intersection of applicable policies. Route selection may rank only routes in that permitted set. A forbidden route must never be used as automatic fallback.

Client-to-home-server and home-server-to-community-server connections are evaluated separately. A route choice on one connection does not automatically dictate the route on another.

Tor and I2P need explicit connector/adapter designs and integration tests. They are not assumed to be drop-in libp2p transports. Transport anonymity is also different from identity privacy: authenticating to a server still reveals the authenticated application identity to that server.

## 11. Logical subsystems

| Subsystem | Main responsibility |
|---|---|
| Identity | User/server identities, keys, signatures and identity lifecycle |
| Registration | Home-server registration, local profiles and attestations |
| Discovery | Signed descriptors, endpoint lookup, aliases and cache |
| Federation | Server authentication, protocol negotiation and reliable event exchange |
| Membership | Community membership and local profile |
| Authorization | Roles, permissions, bans and admission policies |
| Community messaging | Channels, message history, live delivery and synchronization |
| Direct messaging | Encrypted envelopes, home-server routing and inbox |
| Notifications | Mentions, replies, persistent events and acknowledgements |
| Presence | Temporary sessions with expiry and privacy controls |
| Transport | Peer connections, relays and route policy |
| Storage | Persistent records, message/event queues, migrations and backup |

These are logical boundaries, not a mandate for separate processes. Begin with a modular monolith.

## 12. Technology direction and open choices

| Area | Current position | Status |
|---|---|---|
| Server language | Go | Selected by project owner (ADR-001) |
| Networking | Go libp2p / go-libp2p | Selected; adapter prototype required (ADR-001) |
| Database | SQLite local-file database for the initial prototype; account schema v1 in [`user-storage-sqlite-v1.md`](user-storage-sqlite-v1.md) | Selected by project owner (ADR-005) |
| Serialization | Protocol Buffers, CBOR and canonical JSON considered for different use cases | Open ADR; canonical signed bytes must be specified |
| Client | Shared browser/native application logic preferred | Framework open; test browser networking constraints early |
| E2E encryption | Study established Signal and MLS designs | Open security specification |
| Discovery | Local cache first; decentralized DHT and multiple bootstrap nodes possible | Phased design |
| Tor / I2P | Optional connectivity | Later integration work |

Browser clients have different networking capabilities from native applications. WebAssembly does not provide unrestricted native TCP/UDP sockets; browser-compatible transports and adapters need an early feasibility prototype.

## 13. Security and trust boundaries

Key risks include identity-key compromise, malicious home-server attestations, malicious community operators, discovery poisoning, Sybil identities, spam, replay/duplicate delivery, metadata leakage, infrastructure outages and data loss.

The architecture should:

- Verify signatures and identity-to-server associations before trusting claims.
- Treat a server's attestation as that server's claim, not universal truth.
- Keep community moderation authority separate from global identity ownership.
- Use unique event IDs, validity/expiry and sequence rules to reduce replay and stale-state problems.
- Make event delivery idempotent and retry-safe.
- Apply rate, size, concurrency and storage limits to untrusted federation inputs.
- Minimize logs and retained metadata.
- Provide backup/export/migration; identity survival alone does not recover server-hosted data.
- Document what relays and transports can observe.

A dedicated threat model must be expanded as protocols are specified.

## 14. Architecture governance

The project is intentionally designed for detailed, independently implementable specifications. Significant decisions belong in ADRs. Protocol specifications must define participants, trust assumptions, message formats, serialization/signature rules, authentication, authorization, state machines, errors, retries, acknowledgements, security, version compatibility and test vectors.

Coding agents must implement the documented contracts, test all meaningful behavior and keep Markdown specifications and TiddlyWiki knowledge pages synchronized. See [`../../AGENTS.md`](../../AGENTS.md), [`../protocols/README.md`](../protocols/README.md) and [`../decisions/ADR-000-template.md`](../decisions/ADR-000-template.md).

## 15. Glossary and canonical distinctions

- **User identity:** long-lived cryptographic identity controlled by a user.
- **Local account:** a server's record and profile for a registered identity.
- **Home server:** the user's current registration and persistent inbox provider.
- **Community server:** server authoritative for its community; it may or may not be the user's home server.
- **Server ID:** stable application-level identity of a logical Acord server.
- **Peer ID:** identity in the underlying peer-to-peer networking layer.
- **Descriptor:** signed, time-limited statement describing a server's network endpoints/capabilities.
- **Location record:** user-authorized signed statement naming the user's current home server.
- **Federation event:** application event exchanged between servers.
- **Inbox envelope:** persisted encrypted direct-message payload awaiting retrieval.
- **Presence:** temporary live-session state, not membership or account status.
