# ADR-007: Milestone 4 peer mesh and profile policy

- **Status:** Accepted
- **Date:** 2026-12-09
- **Owners:** Project owner
- **Related:** [ADR-001](ADR-001-go-and-libp2p.md), [ADR-003](ADR-003-prototype-first-roadmap.md), [Milestone 4 plan](../development/MILESTONE-4-PLAN.md), [federation v1](../protocols/federation-v1.md)

## Context

Milestone 4 needs a two-server journey while preserving Acord's purpose: independently operated servers form a federation without one organization owning global identity, hosting, discovery or network control. The earlier draft limited federation to configured peers and left peer trust policy unresolved. The project owner also selected active home-server accounts, home-server profile snapshots and refresh when a profile is opened.

## Decision drivers

- No central directory or seed may become an authority over server identities or community access.
- A new server needs a practical first-contact mechanism in the TCP-only prototype.
- A server learned through a peer must be independently verifiable and subject to local policy.
- Peer discovery must have finite resource and privacy bounds.
- The M4 implementation must remain small enough to complete the cross-server client journey.

## Decision

1. **Use a bounded partial peer mesh in M4.** Operators may configure initial seed multiaddresses. After authenticating a peer, servers exchange bounded lists of signed descriptors. A receiver verifies every descriptor, persists its sequence floor, and by default may automatically dial valid discovered peers subject to local allow/deny and route policy.
2. **Seeds and introducers confer no authority.** A self-signed descriptor proves control of a server key and the signed endpoint statement only. It does not establish reputation, safety, endorsement or authorization. All federation data operations remain separately authenticated, authorized and rate-limited.
3. **Keep the mesh bounded and opt-out capable.** The protocol specifies maxima for connections, descriptor cache, high-water state, concurrent and repeated dials. Config v4 provides operator switches for peer exchange and automatic dialing, plus explicit opt-in for private discovered routes. Operators may also use existing peer allow/deny policy.
4. **Defer public discovery infrastructure.** DHT publication/lookup, public bootstrap infrastructure, aliases, NAT traversal and relay fallback are Milestone 7. A fresh server still needs a reachable operator-supplied seed or manually provided peer. Established nodes do not depend on one central service or one permanent seed.
5. **Require active home accounts for cross-server membership.** The community server verifies a signed active profile from the user's home server; if the home server cannot be reached, join/session renewal fails without creating membership. Community operators control new remote admission with an `open`/`closed` setting; it defaults to `open`. Existing members can renew a session while admission is closed. M4 has no invites or per-user remote admission list.
6. **Use the home profile as the community snapshot.** Community overrides are deferred. Opening a profile immediately shows the latest verified cache and automatically requests refresh; successful verification replaces it atomically, while failure preserves the previous snapshot and communicates staleness.

## Alternatives considered

### Configured peers only

Simple and low exposure, but it does not let independently operated servers discover one another transitively and makes each deployment depend on its own manually curated peer list.

### Public DHT in Milestone 4

Could provide broader discovery, but requires additional record publication, provider selection, poisoning/Sybil defenses and operational bootstrap policy before the two-server user journey. It is not necessary to validate cross-server membership and messaging.

### Trust all introduced peers

Rejected. A signed identity authenticates a key, not operator behavior. Peer introductions do not change authorization or trust decisions.

## Consequences

### Positive

- Independent operators can form transitive server connectivity without a central directory.
- The two-server prototype exercises the identity, descriptor and federation foundations needed for later decentralized discovery.
- Community membership and messages remain controlled by the community host; user accounts remain controlled by home servers.

### Negative / trade-offs

- First contact still needs an out-of-band seed/address.
- Peer lists are incomplete hints; reachability is not guaranteed and disconnected nodes can hold stale descriptors.
- TCP-only reachability means peers behind restrictive NATs may remain unreachable until later transport work.

### Security and privacy

- A malicious peer can introduce valid descriptors for malicious or unreachable servers. Independent validation prevents forged identity/endpoint claims, while bounded dials, route policy and deny rules limit exposure.
- The mesh can expose server relationships and endpoints to peers. Operators may disable peer exchange and automatic outbound dialing.
- A signed active profile proves that the home server issued the claim, not that its content is truthful. Community hosts decide whether to admit the user under the fixed M4 active-account rule.
- Profile refresh can disclose which community member's profile is being viewed to that member's home server. No profile push or background refresh occurs.

### Operations and maintenance

- Operators must configure at least one reachable seed for first contact, publish valid TCP descriptors and keep seed lists/addresses current.
- Local resource limits may be stricter than protocol maxima.

## Compatibility and migration

The peer-list operation is specified in federation v1 before implementation. The descriptor payload/signature format remains server descriptor v1. Server config v4 adds three network booleans and one community admission field while configs v1–v3 retain their existing semantics. The HTTP profile-refresh route keeps its method/path but changes its draft request binding from caller-supplied descriptor to the empty JSON object; API v2 is new and not yet implemented. No deployed Milestone 4 contract exists to migrate.

## Validation

Milestone 4 implementation must test a three-node transitive topology, malformed/expired/equivocating peer descriptors, malicious introductions, route and deny policy, bounded cache/dial exhaustion, restart persistence of high-water state, membership rejection when the home server is unavailable, profile refresh success/failure, and the complete two-server message journey.

## Follow-up work

- [ ] Milestone 7: specify and evaluate DHT/multiple public bootstrap sources, NAT traversal and relay fallback under explicit transport privacy policy.
- [ ] Robustness phase: quantify discovery poisoning/Sybil exposure and monitor resource ceilings under adversarial peers.
