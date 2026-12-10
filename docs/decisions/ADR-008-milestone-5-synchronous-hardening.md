# ADR-008: Milestone 5 hardens synchronous federation

- **Status:** Accepted
- **Date:** 2026-12-10
- **Owner:** Project owner
- **Related:** [ADR-003](ADR-003-prototype-first-roadmap.md), [Milestone 5 robustness specification](../development/MILESTONE-5-ROBUSTNESS-SPEC.md), [federation v1](../protocols/federation-v1.md), [community and messaging v1](../protocols/community-messaging-v1.md)

## Context

The Milestone 5 roadmap draft called for durable federation queues, acknowledgements, retry and deduplication without identifying which events would cross server boundaries. Milestone 4 deliberately keeps community message history at the community host. Its server-to-server federation operations are synchronous descriptor, peer-list and signed home-profile reads. Live community message events are ephemeral and clients recover missed changes from the community server's durable history.

Adding a general durable queue without an event class would create new retention, authority, privacy, compatibility and abuse rules before a user journey requires them.

## Decision

1. Milestone 5 adds no durable federation outbox, inbox, or cross-server event queue.
2. Community message bodies and history remain exclusively at their community host. Milestone 5 MUST NOT copy them to home servers or other peers.
3. Milestone 5 hardens the existing synchronous federation reads and the current client-to-community write/event-recovery path. It preserves current v1 wire contracts and their documented bounded retry behavior.
4. Existing community message idempotency, durable message IDs/sequences, HTTP mutation responses and history catch-up remain the reliability mechanisms for the prototype. WebSocket notifications remain best-effort hints, not durable delivery acknowledgements.
5. Durable queues may be reconsidered only when a specific non-content or encrypted event class has an approved delivery requirement and a canonical protocol specification. Milestone 6's encrypted DM inbox is specified separately and does not inherit an unspecified generic event queue.

## Consequences

- The M5 exit criteria measure bounded retry, idempotent writes and recoverable history for existing synchronous operations; they do not claim server-to-server at-least-once delivery.
- No queue-specific event IDs, acknowledgement states, retention periods or queue quotas are introduced in M5.
- Federation v1 remains read-only. Any future asynchronous delivery operation requires a separately versioned protocol and an explicit authority/privacy decision.
- A community server outage remains an availability interruption for its messages; the user's home server does not act as a message mirror.

## Alternatives considered

### Replicate community messages to home servers

Rejected for M5 because it would change the M4 locality boundary, duplicate persistent user content and add retention/deletion consistency requirements without a product requirement.

### Add generic queues for unspecified events

Rejected because event ownership, payload, audience, privacy, expiry and acknowledgement semantics cannot be safely defined as an untyped transport abstraction.

### Add membership/profile lifecycle notices

Deferred. No current client journey requires home-server notification of remote community membership or profile changes; refresh-on-open and community-local membership remain the specified behavior.
