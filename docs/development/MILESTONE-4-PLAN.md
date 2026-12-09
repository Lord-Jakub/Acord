# Milestone 4 Plan — Networked Two-Server Prototype

- **Status:** Proposed technical plan and protocol contracts; not yet owner-accepted
- **Goal:** A user registered on home server A joins a community on independently operated server B, reads/sends messages there using the same identity, and can inspect other members' profiles.
- **Canonical protocol drafts:** [server descriptor v1](../protocols/server-descriptor-v1.md), [federation v1](../protocols/federation-v1.md), [cross-server membership v1](../protocols/cross-server-membership-v1.md), and [federated community client API v1](../protocols/federated-community-v1.md).
- **System boundaries:** [architecture overview](../architecture/overview.md), [server identity and handshake v1](../protocols/server-identity-and-handshake-v1.md), [user identity v1](../protocols/user-identity-v1.md), [community and messaging v1](../protocols/community-messaging-v1.md), [ADR-003](../decisions/ADR-003-prototype-first-roadmap.md).

## 1. Scope

Milestone 4 extends the single-server client prototype into one narrow cross-server journey. Server A is the user's home server and remains authoritative for the local account/profile. Server B hosts the community and remains authoritative for membership, roles, channels and message history. The client connects directly to B for community actions while proving control of the same identity registered at A.

Included:

- Signed server descriptors and verified endpoint refresh from explicitly configured bootstrap peers or already authenticated peers.
- Server-to-server peer authentication using the existing handshake v1 followed by bounded federation v1 descriptor/profile requests.
- A cross-server membership challenge and community-scoped API v2 session.
- Community-local cached profile/avatar projection from the verified home profile.
- Community messages, history and live updates hosted only at B; the client connects to B and uses v1 message ordering, authorization, idempotency and event-recovery semantics under the v2 route family.
- Message author avatar rendering and a profile view opened by clicking the author's name or avatar, including for members whose home server is A.
- A reproducible local two-server runbook and protocol conformance fixtures.

Not included:

- Public DHT, central directory, global server list, human-readable server aliases or automatic arbitrary server discovery. Initial peers/descriptors are operator supplied or exchanged through an authenticated peer already known to the node.
- Offline membership joins, durable federation queues, guaranteed delivery, retries across restart, message history replication to home servers, direct messages, presence or end-to-end encryption.
- Home-server migration, identity succession, multiple devices with independent revocation, per-community profile override in the initial proposal, or a full moderation UI.

## 2. User journey

1. Start two independently configured servers A and B. B has one community; each server has a stable root identity and its own database.
2. Operators configure at least one initial libp2p TCP multiaddress as a bootstrap peer. Each node authenticates its server identity using peer handshake v1. The connection is not treated as authorization to exchange arbitrary data.
3. User creates/restores an identity and registers/logs in at A using the existing M3 client flow.
4. User selects or enters B's community endpoint and verifies B's displayed server ID/community before signing a join proof.
5. B verifies the proof, obtains and verifies the active profile from A over federation v1, applies local admission policy, creates membership and issues a community-scoped session.
6. Client connects directly to B to list channels, retrieve history, send messages and receive live events. Messages and channel history remain on B.
7. Chat displays each author's cached profile avatar and name. Clicking either opens that member's profile from B's community-local profile cache. Explicit refresh asks B to fetch the latest signed profile from that member's home server.
8. Disconnect and reconnect; the client reauthenticates, retrieves message gaps by channel sequence and continues using its same user identity.

The client MUST show the home-server and community-server identities as separate values. A user's home server is not silently replaced by B, and B's community server identity is not inferred from a Peer ID or display name.

## 3. Protocol contract index

The protocol drafts define the implementation-independent wire boundaries and public test vectors. They are proposals until owner review. Protocol implementation MUST NOT begin against an unstated alternative wire shape.

1. **Server descriptor v1:** root-key signature, canonical endpoint list, capabilities, freshness, sequence high-water mark and explicit-bootstrap behavior.
2. **Federation v1:** authenticated server stream, bounded deterministic-CBOR request/response frames, descriptor retrieval and nonce-bound signed home-profile/avatar lookup.
3. **Cross-server membership v1:** community-server challenge, user-key proof, home-profile verification, membership idempotency, scoped session, leave and errors.
4. **Federated community client API v1:** API v2 route family, remote-member profile/avatar projection, message/session/event semantics and client profile-view behavior.
5. **Existing contracts reused:** server identity/handshake v1, user identity v1, avatar API v1 and community/messaging v1. Any incompatibility requires an explicit new version, not a silent reinterpretation.

Fixtures in [`../protocols/test-vectors/milestone-4-v1.json`](../protocols/test-vectors/milestone-4-v1.json) cover descriptor, home-profile attestation, join challenge and user proof signed bytes. These keys are public test-only values.

## 4. Implementation sequence

1. Owner reviews and resolves the open choices in the four proposed protocol documents. Record any material architectural choice in an ADR.
2. Implement descriptor encoding/signature verification, sequence/rollback persistence and config/bootstrap integration with valid, malformed, expired and equivocation fixtures.
3. Extend the libp2p adapter to retain authenticated peer identity for federation streams; implement bounded federation requests, descriptor retrieval and signed home-profile/avatar lookup across two processes.
4. Add schema migrations for community memberships keyed by stable `user_id` independently of local `users` rows, scoped sessions, remote profile snapshots and media. Test migration from the current M3 schema and rollback/atomicity.
5. Implement API v2 community join challenges, proof checks, home-profile verification, membership authorization and community-scoped session tickets.
6. Implement client server selection for a known community endpoint, server identity confirmation, home identity reuse, community chat, message author profile/avatar rendering and clickable profile view.
7. Exercise failure paths and restart/reconnect/history catch-up with two independent local server processes. Confirm A has no copy of B's community messages.
8. Synchronize architecture/status/wiki documentation, run `make check`, frontend checks/build and a complete local two-server desktop/web journey.

## 5. Acceptance criteria

- Two distinct server IDs and transport Peer IDs authenticate over the supported local TCP profile; wrong identity/key, stale descriptor and sequence equivocation are rejected.
- A user registered at A joins B using their existing root key; invalid, replayed, expired and wrong-community proofs are rejected, and duplicate join does not create duplicate membership.
- B verifies a nonce-bound profile response from A and rejects wrong home identity, user key, signature, nonce, status or avatar digest.
- The user can read/send/edit/delete messages at B under B's community policy. Message ordering, idempotency and history cursor behavior match community/messaging v1.
- Chat displays profile avatars when available; missing avatar falls back accessibly. Clicking name/avatar opens the correct stable `user_id` profile, and profile origin/home server is shown.
- Reconnect/history catch-up works; community messages are stored only at B; home server A receives no message body.
- Compatibility tests prove API v1 behavior remains unchanged and API v2 sessions cannot authorize another community/server.
- A clean Linux development machine can reproduce the two-server journey without public services.

## 6. Open decisions before implementation

The protocol drafts recommend defaults but label them as unaccepted proposals:

- Whether M4 requires every participant to have an active home-server account attestation, or permits local-only/self-hosted identities.
- Whether the community displays the home profile snapshot only, or supports a community-specific display-name/avatar override.
- How often the community refreshes remote profiles and how stale profile snapshots are shown. Draft default: fetch at join and on explicit profile open; do not promise live synchronization.
- Which descriptor-source trust policy determines which authenticated peers may be queried/connected automatically.

The first implementation should use only explicit operator-configured seed peers for server federation; the client still asks the user to select or enter the community endpoint. A user-facing bootstrap list with automatic community connections, decentralized discovery and resilient reachability are later Milestone 7 work.
