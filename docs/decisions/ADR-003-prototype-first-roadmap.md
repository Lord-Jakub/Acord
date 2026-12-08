# ADR-003: Prototype-first product sequence

- **Status:** Accepted
- **Date:** 2026-12-08
- **Decision owners:** Project owner

## Context

The original roadmap placed broad persistence, federation reliability and operational maturity ahead of a usable client experience. The project owner has decided to prioritize a working prototype that demonstrates Acord's core network, base protocols, user identity and client journey before investing in broad hardening.

## Decision

Prioritize the following sequence:

1. **Milestone 1 (complete):** server process and authenticated network-node foundation.
2. **Milestone 2:** user identity and the minimum persistence needed by a prototype.
3. **Milestone 3:** a usable single-server client and its base identity/community/messaging protocols.
4. **Milestone 4:** a reproducible two-server prototype with cross-server membership and community messaging.
5. **Milestone 5:** robustness, reliability, scale, operational and platform hardening.
6. Later milestones add direct messages, decentralized discovery, privacy transports and portability.

Protocol specifications, security/privacy boundaries, authentication, authorization, input validation and focused correctness tests remain required during prototype work. Broad failure matrices, load and fault-injection testing, production operations and wider platform support are concentrated in Milestone 5 unless a concrete risk or contract requires them sooner. Prototype behavior and its availability limits must be described honestly.

## Consequences

- The first major product target is an end-to-end usable client, followed by a networked two-server user journey.
- Database and application abstractions should meet current prototype needs without speculative generalization.
- Reliable federation guarantees are not implied by the initial two-server prototype; they are specified and implemented as hardening work.
- The project may gather user feedback earlier, while preserving security and interoperability requirements at every communication boundary.

## Alternatives considered

- Completing production-grade reliability, operations and platform coverage before building a client was rejected because it delays feedback on whether the core product works.
- Shipping an undocumented or security-improvised prototype was rejected; implementation-agnostic protocol specifications and essential security requirements still apply.
