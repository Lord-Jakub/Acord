# Acord Protocol Catalogue and Baseline Rules

**Status:** Protocol catalogue; the server handshake v1 is specified, other areas remain conceptual or open
**Version:** 0.1

The accepted first peer identity and handshake protocol is specified in [`server-identity-and-handshake-v1.md`](server-identity-and-handshake-v1.md). Implementations must conform to that document rather than infer behavior from Go code.

The portable encrypted root-key file format is specified in [`../architecture/server-keystore-v1.md`](../architecture/server-keystore-v1.md); mnemonic recovery remains independent of that local file.

The accepted local operator health API for Milestone 1 is specified in [`server-health-api-v1.md`](server-health-api-v1.md).

The operator-facing CLI, JSON config, server lifecycle, and peer-state contract is specified in [`../architecture/server-process-v1.md`](../architecture/server-process-v1.md).

## 1. Purpose

Acord application protocols define how clients and independently operated servers exchange authenticated, versioned application data. The networking layer provides connections and streams; Acord protocols define the meaning and validity of the messages carried over those connections.

The protocols must be independent of any one transport implementation. Go libp2p is selected for the network adapter (ADR-001), but application messages must not embed transport-specific types as their identity or business semantics.

Every communication boundary in Acord—including server-to-server protocols, client APIs, health/control APIs, and exchanged file formats—must have a canonical, implementation-agnostic specification detailed enough for an independent implementation to interoperate. The spec defines behavior; code, generated schemas and TiddlyWiki pages are not substitutes. See the same requirement in `AGENTS.md`.

## 2. Protocol catalogue

| Protocol area | Participants | Responsibility | Priority |
|---|---|---|---|
| Peer handshake and capability negotiation | Server ↔ server | Authenticate server identity association; exchange the v1 probe capability | Specified in v1; first network milestone |
| Local health API | Operator/monitor ↔ local server | Report liveness and readiness | Accepted for Milestone 1 |
| Identity and registration | Client ↔ home server | Register/authenticate an identity and obtain local account data/attestations | Before local app |
| Server descriptor and discovery | Server ↔ discovery peers; server ↔ server | Publish/resolve signed endpoints and capabilities | Basic descriptor early; decentralized lookup later |
| Identity location / migration | User/client ↔ servers | Publish the user's signed current home-server location | Later |
| Membership | Client/home server ↔ community server | Request, approve, reject, leave and revoke community membership | Before federated community use |
| Community messaging | Client ↔ community server | Send, retrieve and synchronize community messages | Single-server MVP |
| Federation delivery | Server ↔ server | Reliable, authenticated, idempotent event exchange | Federation foundation |
| Direct-message inbox | Home server ↔ home server; client ↔ home server | Deliver encrypted envelopes and retrieve them offline | Later |
| Notifications | Community server ↔ home server; client ↔ home server | Deliver persistent mention/reply events | Later |
| Presence | Client ↔ community server; optionally server ↔ server | Temporary session status with expiry and privacy controls | Optional/later |
| Transport policy | Client/server connection managers | Enforce allowed/preferred/forbidden route policy | Required before multi-transport fallback |

The table is a logical catalogue. Some areas may share a stream or implementation package, but their responsibilities and versioning must remain explicit.

## 3. Protocol identifiers and versioning

The handshake v1 identifier is fixed as `/acord/peer/handshake/1.0.0` by its specification. Other Acord protocol identifiers remain open; candidate examples are:

```text
/acord/identity/1.0.0
/acord/federation/1.0.0
/acord/membership/1.0.0
/acord/community/1.0.0
/acord/inbox/1.0.0
/acord/notification/1.0.0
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

The handshake v1 uses RFC 8949 core deterministic CBOR. Serialization choices for other protocol families remain open. Signatures must never depend on ambiguous or non-canonical serialization.

## 6. Core protocol descriptions

### 6.1 Peer handshake and capability negotiation

The implementation-independent v1 contract is [`server-identity-and-handshake-v1.md`](server-identity-and-handshake-v1.md). It defines identity derivation and recovery, the signed transport binding, exact CBOR arrays and framing, state transitions, policy, errors, resource limits and test vectors. It authenticates a server identity but grants no application authorization. Future changes require a new protocol version or a compatible extension as specified there.

### 6.2 Identity registration and server attestation

**Purpose:** Let a user register an identity with a home server and allow that server to issue signed claims about its local registration.

**Participants:** User client and home server; attestations may later be verified by community servers.

**Conceptual registration flow:**

1. Client creates or imports an identity using the specified key-management process.
2. Client proves control of the identity to the home server.
3. Server checks local registration policy and uniqueness rules.
4. Server creates a local account mapping, username/profile and home-server relationship.
5. Server returns registration status and, where defined, a signed attestation.
6. Client stores the server association and required account metadata safely.

**Attestation claims:** An attestation may assert that an identity is registered, its registration date, current registration status or a policy-specific standing claim. It represents the issuer's claim only; verifiers decide whether to trust the issuer and the claim type.

**Invariants:** The server does not own the user's private key or global identity. A local username is not a global ID. Attestation expiry, revocation and status-check semantics must be explicit.

**Open details:** Identity format, key algorithms, account recovery, device credentials, proof-of-control challenge, attestation schema and revocation semantics are not yet finalized.

### 6.3 Server descriptor and discovery

**Purpose:** Allow peers to find current endpoints and capabilities for a stable server identity.

**Conceptual descriptor fields:**

- Stable `server_id`.
- Endpoint list, each with a transport/type and address.
- Supported protocol/capability identifiers.
- Monotonic descriptor sequence.
- Creation/expiry information.
- Server signature.

**Resolution order:** local cache → attempt a still-valid cached route → verify a signed update from a known/previous server if available → decentralized discovery fallback.

**Invariants:** Endpoint changes do not change server identity. A descriptor must be authenticated and checked for expiry/sequence before replacing cached data. A discovery provider supplies a claim, not authority to redefine the server identity.

**Open details:** Canonical descriptor encoding, signature scheme, endpoint normalization, DHT record rules, provider trust, anti-poisoning policy and alias format require specification. Do not build a global DHT as a prerequisite for the local MVP.

### 6.4 Membership protocol

**Purpose:** Create and manage a user's membership in a community hosted by a server other than their home server.

**Participants:** User client, home server (where needed for identity/attestation), and community server.

**Conceptual flow:**

1. Client contacts the community server and presents proof of identity control.
2. Community server applies its admission policy.
3. If its policy requires a home-server attestation, it resolves the home server and verifies the attestation and issuer policy.
4. Community server accepts or rejects the request.
5. On acceptance, it creates a local membership record and assigns local profile/permissions.
6. Leave, kick, ban, suspension and reinstatement are explicit state transitions.

**Invariants:** Membership is local to the community. The community server cannot change the user's global identity or home-server assignment. Home-server-based admission policy is optional and community-controlled.

**Open details:** Request authentication, attestation freshness, membership IDs, status machine, role model, ban scope and appeal/audit requirements need a dedicated normative document.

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

**Open details:** Message ID format, channel sequence scope, pagination tokens, edit/delete history semantics, retention, attachments and cursor consistency require a dedicated specification.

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

**Open details:** Queue retention, batch format, acknowledgement scope, ordering, dead-letter behavior, retry schedule and backpressure require specification.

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
