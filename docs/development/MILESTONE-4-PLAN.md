# Milestone 4 Plan — Networked Two-Server Prototype

- **Status:** Milestone 4 implementation is complete. Independent-process federation, community join, message locality, restart persistence and route-policy behavior pass; frontend type/build checks pass. Interactive browser/Wails review and live WebSocket reconnect verification remain validation follow-ups. Product and topology decisions are recorded in [ADR-007](../decisions/ADR-007-milestone-4-peer-mesh-and-profile-policy.md).
- **Goal:** A user registered on home server A joins a community on independently operated server B, reads/sends messages there using the same identity, and can inspect other members' profiles.
- **Canonical protocol specifications:** [server descriptor v1](../protocols/server-descriptor-v1.md), [federation v1](../protocols/federation-v1.md), [cross-server membership v1](../protocols/cross-server-membership-v1.md), and [federated community client API v1](../protocols/federated-community-v1.md).
- **System boundaries:** [architecture overview](../architecture/overview.md), [server identity and handshake v1](../protocols/server-identity-and-handshake-v1.md), [user identity v1](../protocols/user-identity-v1.md), [community and messaging v1](../protocols/community-messaging-v1.md), [ADR-003](../decisions/ADR-003-prototype-first-roadmap.md).

## 1. Scope

Milestone 4 extends the single-server client prototype into one narrow cross-server journey. Server A is the user's home server and remains authoritative for the local account/profile. Server B hosts the community and remains authoritative for membership, roles, channels and message history. The client connects directly to B for community actions while proving control of the same identity registered at A.

Included:

- Signed server descriptors and verified endpoint refresh from operator-supplied seed peers and authenticated peer exchange.
- Server-to-server peer authentication using the existing handshake v1 followed by bounded federation v1 peer-discovery, descriptor and profile requests.
- A cross-server membership challenge and community-scoped API v2 session.
- Community-local cached profile/avatar projection from the verified home profile.
- Community messages, history and live updates hosted only at B; the client connects to B and uses v1 message ordering, authorization, idempotency and event-recovery semantics under the v2 route family.
- Message author avatar rendering and a profile view opened by clicking the author's name or avatar, including for members whose home server is A.
- A reproducible local two-server runbook and protocol conformance fixtures.

Not included:

- Public DHT, central directory, global server list and human-readable server aliases. The M4 peer-exchange mesh discovers peers transitively from operator-supplied seeds; DHT record publication/lookup and discovery without any reachable seed are deferred.
- Offline membership joins, durable federation queues, guaranteed delivery, retries across restart, message history replication to home servers, direct messages, presence or end-to-end encryption.
- Home-server migration, identity succession, multiple devices with independent revocation, per-community profile overrides, or a full moderation UI.

## 2. User journey

1. Start two independently configured servers A and B. B has one community; each server has a stable root identity and its own database. For the local test profile, configure `allow_private_peer_routes: true` so loopback/private descriptors are eligible; production operators keep the default false unless their network needs private routing.
2. Operators may configure initial libp2p TCP seed multiaddresses. Each node authenticates server identity using peer handshake v1. Connected peers exchange bounded lists of signed descriptors; eligible descriptors are validated and may be dialed automatically under local route and resource policy. Neither a seed nor an introducer gains authority over the receiving node.
3. User creates/restores an identity and registers/logs in at A using the existing M3 client flow.
4. User selects or enters B's community endpoint and verifies B's displayed server ID/community before signing a join proof.
5. B verifies the proof, obtains and verifies the active profile from A over federation v1, applies local admission policy, creates membership and issues a community-scoped session.
6. Client connects directly to B to list channels, retrieve history, send messages and receive live events. Messages and channel history remain on B.
7. Chat displays each author's cached profile avatar and name. Clicking either opens the profile view immediately from B's community-local snapshot and triggers a refresh from that member's home server. The view shows the snapshot while refreshing and updates it only after verification; on failure it keeps the snapshot and shows its observation time.
8. Disconnect and reconnect; the client reauthenticates, retrieves message gaps by channel sequence and continues using its same user identity.

The client MUST show the home-server and community-server identities as separate values. A user's home server is not silently replaced by B, and B's community server identity is not inferred from a Peer ID or display name.

## 3. Protocol contract index

The protocol specifications define the implementation-independent wire boundaries and public test vectors. Implementations MUST follow these contracts and MUST NOT introduce an unstated alternative wire shape.

1. **Server descriptor v1:** root-key signature, canonical endpoint list, capabilities, freshness, sequence high-water mark and explicit-bootstrap behavior.
2. **Federation v1:** authenticated server stream, bounded deterministic-CBOR request/response frames, transitive peer descriptor exchange, descriptor retrieval and nonce-bound signed home-profile/avatar lookup.
3. **Cross-server membership v1:** community-server challenge, user-key proof, home-profile verification, membership idempotency, scoped session, leave and errors.
4. **Federated community client API v1:** API v2 route family, remote-member profile/avatar projection, message/session/event semantics and client profile-view behavior.
5. **Existing contracts reused:** server identity/handshake v1, user identity v1, avatar API v1 and community/messaging v1. Any incompatibility requires an explicit new version, not a silent reinterpretation.

Fixtures in [`../protocols/test-vectors/milestone-4-v1.json`](../protocols/test-vectors/milestone-4-v1.json) cover descriptor, home-profile attestation, join challenge and user proof signed bytes. These keys are public test-only values.

## 4. Implementation sequence

1. Implement descriptor encoding/signature verification, sequence/rollback persistence, config v4/seed integration and bounded peer exchange with valid, malformed, expired, equivocation and malicious-introduction fixtures.
2. Extend the libp2p adapter to retain authenticated peer identity for federation streams; implement bounded federation requests, descriptor retrieval and signed home-profile/avatar lookup across two processes.
3. Add SQLite schema migration 3 for community memberships keyed by stable `user_id` independently of local `users` rows, scoped sessions, remote profile snapshots and media, and peer-state format v2 migration for descriptor high-water marks. Test migration from the current M3 schema and rollback/atomicity.
4. Implement API v2 community join challenges, proof checks, home-profile verification, membership authorization and community-scoped session tickets.
5. Implement client server selection for a known community endpoint, server identity confirmation, home identity reuse, community chat, message author profile/avatar rendering and clickable profile view.
6. Exercise failure paths and restart/history persistence with independent local server processes. Confirm A has no copy of B's community messages. Verify live WebSocket reconnect behavior in a browser or desktop session.
7. Synchronize architecture/status/wiki documentation, run `make check` and frontend checks/build, then review the client journey interactively.

## 5. Acceptance criteria

- Two distinct server IDs and transport Peer IDs authenticate over the supported local TCP profile; wrong identity/key, stale descriptor and sequence equivocation are rejected.
- Three independent server processes demonstrate transitive peer exchange from one configured seed with descriptor verification, automatic bounded dialing and restart persistence; peer introductions cannot bypass deny/route policy or limits.
- A user registered at A joins B using their existing root key; invalid, replayed, expired and wrong-community proofs are rejected, and duplicate join does not create duplicate membership.
- B verifies a nonce-bound profile response from A and rejects wrong home identity, user key, signature, nonce, status or avatar digest.
- The user can read/send/edit/delete messages at B under B's community policy. Message ordering, idempotency and history cursor behavior match community/messaging v1.
- Chat displays profile avatars when available; missing avatar falls back accessibly. Clicking name/avatar opens the correct stable `user_id` profile, and profile origin/home server is shown.
- Reconnect/history catch-up works; community messages are stored only at B; home server A receives no message body.
- Compatibility tests prove API v1 behavior remains unchanged and API v2 sessions cannot authorize another community/server.
- A clean Linux development machine can reproduce the two-server journey without public services.

## 6. Recorded product and topology decisions

These owner decisions resolve the product questions raised before implementation:

- **Active account required:** every M4 participant must have an active account at a home server. A community join fails closed when the home server cannot provide a valid active profile attestation.
- **Community controls remote admission:** `community.federated_membership` defaults to `open`; operators may set it to `closed` to reject new cross-server joins. Closing admission does not affect existing members or sessions. Invites and per-user remote admission rules are deferred.
- **Home profile snapshot:** the community displays the home-server username, display name, bio and avatar snapshot. Community-specific overrides are deferred.
- **Refresh on profile open:** clicking a name/avatar opens the locally cached snapshot immediately and requests current signed profile data. The community updates its snapshot only after complete validation. Failure preserves the previous snapshot and is visible in the profile view; this is not live synchronization.
- **Decentralized peer topology:** no central directory or seed is authoritative. Operators can supply seed peers to bootstrap reachability. Authenticated peers exchange bounded signed descriptors; each receiver independently verifies and applies local policy before caching or dialing. Acord server identity is self-certifying, not a reputation/trust guarantee.

The M4 peer mesh is a bounded partial mesh, not all-to-all connectivity. Default caps and disclosure/connection rules are specified in [federation v1](../protocols/federation-v1.md), with operator switches in [config v4](../architecture/server-client-api-v1.md#milestone-4-server-configuration-v4). A configured seed is needed for first contact in a fresh deployment; once peers have been learned, no single seed is required for operation among reachable cached peers. DHT publication and lookup, broad public bootstrap infrastructure, NAT traversal and relay fallback remain Milestone 7 work. The client continues to select or enter a community endpoint in M4; the automatic user-facing bootstrap list remains later work.

## 7. Implementation progress

- [x] Config v4 validation and one-way peer-state v1→v2 migration before network listeners.
- [x] Signed descriptor v1 creation/verification and durable high-water/cache persistence.
- [x] Handshake identity is bound to the exact live libp2p connection; authenticated `descriptor.get` and bounded `peer.list` streams are wired into the server.
- [x] Route-policy-aware literal-IP descriptor dialing and bounded discovery queue/concurrency/rate limits.
- [x] Three-node transitive descriptor exchange and dialing at the adapter level.
- [x] Nonce-bound signed home-profile payload encoding, verification, and authenticated `user.profile.get` response from the home server, including active-account filtering, avatar digest validation, and per-peer request limits.
- [x] SQLite migration 3 preserves M3 membership/message data while enabling remote member/message IDs; atomic remote membership/profile snapshot storage and leave cleanup are implemented.
- [x] Independent-process runbook, restart persistence and route-policy rejection verification.
- [x] Cross-server join challenge/proof verification, API v2 scoped sessions and membership-checked authorization, home-profile lookup/cache integration, profile refresh, and client join/message/profile flows are implemented.
- [x] Independent-process join/message journey, three-node process-level descriptor restart verification, community database restart/history persistence and route-policy rejection.
- [ ] Interactive browser/Wails journey and live federated WebSocket disconnect/reconnect verification. The federated event path and history refresh are implemented; manual UI review remains.

The v1 contracts below are ready for implementation. Changes to observable behavior require updating the protocol version or an explicit compatible extension before code relies on them.
