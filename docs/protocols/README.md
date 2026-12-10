# Acord Protocol Catalogue and Baseline Rules

**Status:** Catalogue of implemented and proposed contracts. Milestone 3's single-server client API, community/messaging and avatar behavior are implemented; Milestone 4 contracts are implementation-ready with product and topology decisions recorded in ADR-007.
**Version:** 0.3

The accepted first peer identity and handshake protocol is specified in [`server-identity-and-handshake-v1.md`](server-identity-and-handshake-v1.md). Implementations must conform to that document rather than infer behavior from Go code.

The portable encrypted root-key file format is specified in [`../architecture/server-keystore-v1.md`](../architecture/server-keystore-v1.md); mnemonic recovery remains independent of that local file.

The accepted local operator health API for Milestone 1 is specified in [`server-health-api-v1.md`](server-health-api-v1.md).

The operator-facing CLI, JSON config, server lifecycle, and peer-state contract is specified in [`../architecture/server-process-v1.md`](../architecture/server-process-v1.md).

Milestone 3 remote client behavior is specified in [`client-server-api-v1.md`](client-server-api-v1.md), [`community-messaging-v1.md`](community-messaging-v1.md), and [`avatar-api-v1.md`](avatar-api-v1.md). Client vault/cache, SQLite migration and deployment contracts are in the [system design](../architecture/milestone-3-system-design.md).

Milestone 4 implementation contracts are [server descriptor v1](server-descriptor-v1.md), [federation v1](federation-v1.md), [cross-server membership v1](cross-server-membership-v1.md), and [federated community client API v1](federated-community-v1.md); see [ADR-007](../decisions/ADR-007-milestone-4-peer-mesh-and-profile-policy.md), the [Milestone 4 plan](../development/MILESTONE-4-PLAN.md) and shared [test vectors](test-vectors/milestone-4-v1.json).

## 1. Purpose

Acord application protocols define how clients and independently operated servers exchange authenticated, versioned application data. The networking layer provides connections and streams; Acord protocols define the meaning and validity of the messages carried over those connections.

The protocols must be independent of any one transport implementation. Go libp2p is selected for the network adapter (ADR-001), but application messages must not embed transport-specific types as their identity or business semantics.

Every communication boundary in Acord—including server-to-server protocols, client APIs, health/control APIs, and exchanged file formats—must have a canonical, implementation-agnostic specification detailed enough for an independent implementation to interoperate. The spec defines behavior; code, generated schemas and TiddlyWiki pages are not substitutes. See the same requirement in `AGENTS.md`.

## 2. Protocol catalogue

| Protocol area | Participants | Responsibility | Priority |
|---|---|---|---|
| Peer handshake and capability negotiation | Server ↔ server | Authenticate server identity association; exchange the v1 probe capability | Specified in v1; first network milestone |
| Local health API | Operator/monitor ↔ local server | Report liveness and readiness | Accepted for Milestone 1 |
| User identity and registration core | User client ↔ home server | Derive stable user IDs, prove private-key control and create a server-local account | Implemented core; transport binding specified in API v1 |
| Server descriptor and discovery | Server ↔ seed/known peers; server ↔ server | Exchange signed endpoints and capabilities; bounded peer discovery | Signed descriptor and transitive peer exchange specified for Milestone 4; DHT lookup and public bootstrap infrastructure in Milestone 7 |
| Identity location / migration | User/client ↔ servers | Publish the user's signed current home-server location | Later |
| Membership | User client ↔ community server; community server ↔ home server | Prove user key control, validate home profile, create/leave community-local membership | Milestone 4 implementation contract |
| Community messaging | Client ↔ community server | Send, retrieve, edit/delete and synchronize community messages | Implemented v1 single-server behavior; federated API v1 specified for Milestone 4 |
| Federation | Server ↔ server | Authenticate peers; exchange descriptors, bounded peer lists and nonce-bound public profiles | Synchronous bounded requests; Milestone 5 hardens this contract and defers durable queues under ADR-008 |
| Direct-message inbox | Home server ↔ home server; client ↔ home server | Deliver encrypted envelopes and retrieve them offline | Later |
| Notifications | Community server ↔ home server; client ↔ home server | Deliver persistent mention/reply events | Later |
| Presence | Client ↔ community server; optionally server ↔ server | Temporary session status with expiry and privacy controls | Optional/later |
| Transport policy | Client/server connection managers | Enforce allowed/preferred/forbidden route policy | Required before multi-transport fallback |

The table is a logical catalogue. Some areas may share a stream or implementation package, but their responsibilities and versioning must remain explicit.

## 3. Protocol identifiers and versioning

The handshake v1 identifier is fixed as `/acord/peer/handshake/1.0.0` by its specification. `/acord/federation/1.0.0` is the Milestone 4 implementation contract and is not implemented yet:

```text
/acord/federation/1.0.0
```

Finalize each identifier and its version policy in an ADR or protocol specification before implementation. A protocol version must identify a precisely defined set of message schemas and behavior. Do not silently reinterpret fields or change signature inputs within a compatible version.

Where a protocol defines in-band negotiation, peers should select the highest mutually supported version. The handshake v1 instead uses an exact versioned stream identifier; unsupported versions fail stream negotiation. Unsupported mandatory capabilities must produce a clear error; optional features must not be assumed merely because the peer supports a newer unrelated protocol.

## 4. Shared design requirements

Every protocol specification must define the following, where applicable:

1. Purpose, scope and non-goals.
2. Participants, roles, trust assumptions and authority boundaries.
3. Message names, fields, types, required/optional status and semantics.
4. Serialization and canonicalization rules.
5. Authentication and authorization requirements.
6. Signature input and verification rules for signed objects.
7. State machine and valid message ordering.
8. IDs, sequence numbers, timestamp units, expiry and replay behavior.
9. Idempotency and duplicate handling.
10. Acknowledgements, retries, timeout and backoff rules.
11. Error codes and recovery behavior.
12. Rate, size and resource limits.
13. Version negotiation and compatibility behavior.
14. Security, privacy and logging considerations.
15. Positive/negative examples, fixtures and test vectors.

Do not implement an underspecified security-sensitive behavior by guessing. Resolve it in the spec or an ADR first.

## 5. Common conceptual envelope

Acord needs common metadata for reliable federation events. The following is a **conceptual field checklist**, not a final wire schema:

| Field concept | Purpose | Status |
|---|---|---|
| `protocol` / `protocol_version` | Identify the message family and version | Required concept; wire name open |
| `message_id` / `event_id` | Unique identifier for deduplication | Required concept for durable events |
| `sender_server_id` | Attribute the event to an application server | Required where server-authored |
| `recipient_server_id` | Identify intended server recipient, where applicable | Required where addressed |
| `created_at` | Event creation time with defined unit and clock semantics | Required concept where time matters |
| `expires_at` | Bound validity/retry window where applicable | Conditional |
| `correlation_id` | Connect request, response and related events | Recommended |
| `payload_type` | Identify event type/schema | Required concept |
| `payload` | Protocol-specific content | Required |
| `signature` | Authenticate the signed object when the protocol requires it | Conditional; canonical signing rules open |

Do not assume that every message needs an application-level signature simply because a secure transport exists. Conversely, do not assume transport authentication is sufficient for an object that must remain verifiable after forwarding or storage. Each protocol must state which data is signed, by whom, and over which canonical bytes.

The handshake v1 and Milestone 4 server protocols use RFC 8949 core deterministic CBOR. Any signature MUST cover exact canonical bytes; serialization remains open only for protocol families without a canonical spec.

## 6. Core protocol descriptions

### 6.1 Peer handshake and capability negotiation

The implementation-independent v1 contract is [`server-identity-and-handshake-v1.md`](server-identity-and-handshake-v1.md). It defines identity derivation and recovery, the signed transport binding, exact CBOR arrays and framing, state transitions, policy, errors, resource limits and test vectors. It authenticates a server identity but grants no application authorization. Future changes require a new protocol version or a compatible extension as specified there.

### 6.2 User identity and registration core

The accepted core identity model and registration proof semantics are specified in [`user-identity-v1.md`](user-identity-v1.md), with deterministic derivation and signature fixtures in [`test-vectors/user-identity-v1.json`](test-vectors/user-identity-v1.json). The in-process derivation, proof and account service are implemented in `internal/useridentity` and `internal/useraccount`. The user's root private key stays client-held; mutable usernames and home-server locations are delivery data. The Milestone 3 HTTP/WebSocket routes, sessions, key-vault format and avatar transfer are specified in the documents referenced above.

General attestations about home-server reputation, trustworthiness or identity location remain open. The Milestone 4 profile attestation is a narrow signed claim by a home server about its own active account, not a global trust assertion.

### 6.3 Server descriptor and discovery

The implementation-independent Milestone 4 contract is [`server-descriptor-v1.md`](server-descriptor-v1.md). It defines signed descriptors and bounded transitive exchange among authenticated peers. It does not define public DHT discovery.

Milestone 4 defines descriptor payload, signature, expiry, endpoint normalization and sequence handling in [`server-descriptor-v1.md`](server-descriptor-v1.md), peer exchange policy in [`federation-v1.md`](federation-v1.md), and config v4/state migration in [`server-client-api-v1.md`](../architecture/server-client-api-v1.md) and [`server-process-v1.md`](../architecture/server-process-v1.md). Nodes use operator-supplied seeds for first contact, then exchange descriptors of authenticated neighbors. DHT record rules, provider selection, broad public bootstrap infrastructure and aliases remain later design work; no global DHT is needed for the prototype.

### 6.4 Membership protocol

The Milestone 4 contract is [`cross-server-membership-v1.md`](cross-server-membership-v1.md); home-profile signatures and freshness are in [`federation-v1.md`](federation-v1.md). Membership remains authoritative at the community server and requires an active home account. The selected community profile snapshot and refresh policy is described in [`federated-community-v1.md`](federated-community-v1.md) and ADR-007. Ban scope and appeals remain outside the two-server prototype.

### 6.5 Community messaging and synchronization

**Purpose:** Provide channel messaging whose history is authoritative on the community server.

**Participants:** Client and community server.

**Conceptual operations:**

- Create/send a message.
- Fetch channel history with pagination.
- Subscribe to live updates.
- Synchronize messages after a per-channel cursor.
- Acknowledge a received position where required.
- Edit/delete using explicit events and permission checks, if supported.

**Synchronization concept:** The client stores a cursor representing the last successfully processed position for a channel. On reconnect, it requests events after that cursor. The server returns a bounded page and a new cursor. Ordering semantics must be defined by the community server; database row order must not be used as a substitute.

**Invariants:** The community server owns the community's message history. A home server does not need a full history replica. Offline availability follows the community server's retention policy. Message creation and cursor advancement must avoid silently skipping events.

The single-server implementation contract is [`community-messaging-v1.md`](community-messaging-v1.md). Cross-server client routes and community-scoped sessions are specified in [`federated-community-v1.md`](federated-community-v1.md); both keep the community host authoritative for message history.

### 6.6 Federation event delivery

**Purpose:** Reliably exchange server-authored events without requiring permanent all-to-all connectivity.

**Participants:** Sending and receiving servers.

**Conceptual delivery flow:**

1. Sender creates a uniquely identified event and persists it in an outbound queue.
2. Sender establishes an authenticated, version-compatible connection.
3. Sender transmits the event or batch.
4. Receiver authenticates the sender, validates schema/authorization/expiry and checks the event ID.
5. Receiver persists the event or resulting state before acknowledging durable acceptance.
6. Sender marks acknowledged events complete; otherwise it retries according to bounded retry/backoff policy.

**Invariants:** Delivery is at-least-once at the transport/application boundary unless a future spec states otherwise; receivers must make processing idempotent. An acknowledgement must have an unambiguous meaning (received, validated, durably stored or processed). Duplicate events must not duplicate user-visible results. Expired or invalid events must receive defined errors.

The Milestone 4 protocol [`federation-v1.md`](federation-v1.md) defines only bounded synchronous descriptor/profile requests. Per [ADR-008](../decisions/ADR-008-milestone-5-synchronous-hardening.md), Milestone 5 tests and hardens those operations; it does not add durable event queues, acknowledgements, ordering or server-to-server message replication. Any later delivery contract must first select an event class and define retry, expiry, deduplication, backpressure and version behavior.

### 6.7 Direct-message inbox protocol

**Purpose:** Deliver private messages through home servers so recipients can receive them while offline.

**Participants:** Sender client/home server, recipient home server, recipient client.

**Conceptual flow:**

1. Sender client creates an encrypted message envelope using the selected established E2E design.
2. Sender's home server routes the envelope to the recipient's current home server.
3. Recipient home server authenticates and validates the delivery metadata, then persists the envelope in the recipient inbox.
4. Recipient server acknowledges durable storage.
5. Recipient client authenticates and fetches pending envelopes, then acknowledges retrieval according to the protocol.

**Invariants:** Intermediary servers should not need plaintext message content. The home server is a persistent store-and-forward endpoint, not automatically a plaintext reader. Duplicate delivery must be safe. Device identity, key rotation and revocation must be addressed by the encryption design.

**Open details:** E2E protocol, multi-device session model, envelope format, mailbox quotas, deletion/retention, delivery/read acknowledgements and recovery are open security decisions.

### 6.8 Notification protocol

**Purpose:** Deliver persistent user-directed events, such as mentions and replies, from a community server to a user's home server.

**Conceptual flow:**

1. Community server stores the community message.
2. It determines that a notification event applies to a user.
3. It creates an event with a unique ID and a reference to the community/message/channel.
4. It sends the event to the user's home server, potentially batching events for the same home server.
5. Home server validates, deduplicates and persists the event.
6. Home server acknowledges durable acceptance and later serves the event to the user.

**Invariants:** The community server remains authoritative for the original message. The home server stores notification events/references, not necessarily the complete message. Event retries must not create duplicate notifications.

**Open details:** Notification preference authority, event types, batching, read/delete state, retention and privacy filtering need specification.

### 6.9 Presence protocol

**Purpose:** Represent temporary active sessions, distinct from account registration and community membership.

**Principles:** Presence is ephemeral, expires automatically, can be hidden or restricted, and is shared only with parties that need it. A community server can maintain active client sessions locally. Cross-server presence is optional and should disclose minimal information.

**Open details:** Lease/heartbeat interval, expiry, visibility rules, session identifiers and whether presence is federated.

### 6.10 Home-server location and migration protocol

**Purpose:** Let a user move their home-server service without changing their cryptographic identity.

**Conceptual location record:** identity ID, new home-server ID, monotonic sequence, validity information and user signature over a canonical representation.

**Verification requirements:** Verify the identity, signature, sequence freshness, destination server identity and validity interval. Reject stale or conflicting records according to explicit conflict rules.

**Important distinction:** Updating the identity's home-server location is not the same as migrating the user's profile, devices, inbox or notification history. Data export/import requires a separate protocol and explicit portability guarantees.

**Open details:** Key rotation interaction, concurrent moves, revocation, conflict resolution, expiry and old-server forwarding behavior require a dedicated specification.

## 7. Common error categories

Each protocol must define exact error codes and retryability. At minimum, consider these semantic categories:

- Malformed message or unsupported encoding.
- Unsupported protocol version or mandatory capability.
- Authentication failure / invalid signature.
- Authorization denied.
- Unknown identity, server, community or resource.
- Stale, expired or replayed record/event.
- Duplicate event (normally handled idempotently, not as a fatal failure).
- Rate/resource limit exceeded.
- Temporary unavailable / retry later.
- Permanent policy rejection.
- Internal error (must not expose secrets or sensitive implementation details).

Do not automatically retry permanent authentication, authorization or validation failures. Retry policies must be bounded and must respect event expiry.

## 8. Required protocol test suite

For every protocol version, maintain fixtures for:

- Minimum valid message.
- Fully populated valid message.
- Missing required field.
- Unknown optional field, if forward compatibility allows it.
- Invalid type or out-of-range value.
- Unsupported version/capability.
- Invalid signature or identity association, where applicable.
- Expired and stale sequence.
- Duplicate/replayed event.
- Unauthorized sender or recipient.
- Timeout, retry and acknowledgement behavior.
- Maximum message/batch size and resource limits.

Independent implementations should consume the same fixtures and produce equivalent accept/reject outcomes and state transitions.

## 9. Protocol specification template

Use [`../decisions/ADR-000-template.md`](../decisions/ADR-000-template.md) for architectural choices. For a protocol specification, use this outline:

1. Status, version and change history.
2. Purpose and non-goals.
3. Terminology.
4. Participants and trust assumptions.
5. Dependencies and protocol identifier.
6. Message schemas and field tables.
7. Serialization/canonicalization/signature rules.
8. Authentication and authorization.
9. State machine and exchange sequences.
10. Validation and error codes.
11. Retries, acknowledgements, timeouts and expiry.
12. Idempotency, ordering and replay behavior.
13. Limits and abuse controls.
14. Security and privacy considerations.
15. Version compatibility and migration.
16. Examples and conformance test vectors.

## 10. References for study

These are background references, not automatic design decisions:

- libp2p documentation: https://libp2p.io/docs/
- Go libp2p: https://github.com/libp2p/go-libp2p
- Matrix specification: https://spec.matrix.org/latest/
- ActivityPub: https://www.w3.org/TR/activitypub/
- Nostr protocol proposals: https://github.com/nostr-protocol/nips
- W3C Verifiable Credentials: https://www.w3.org/TR/vc-data-model/
- Tor onion services: https://support.torproject.org/tor-browser/features/onion-services/
- I2P documentation: https://i2p.net/en/docs/

Study these systems for established patterns and trade-offs. Do not copy incompatible assumptions blindly.
