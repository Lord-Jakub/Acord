# ADR-001: Go and libp2p

- **Status:** Accepted
- **Date:** 2026-12-07
- **Decision owners:** Project owner

## Context

The architecture baseline left implementation language and network stack as candidates. The project owner has explicitly selected Go and libp2p. Acord needs a maintainable server implementation with independently operated nodes and a transport layer that does not define application identity or protocol semantics.

## Decision

- Implement the server and its initial application services in Go.
- Use the Go implementation of libp2p for the server-to-server networking adapter.
- Keep libp2p types inside the network adapter. Application `server_id` values and versioned Acord protocols remain independent from libp2p Peer IDs and wire types.
- Prototype the smallest two-node local exchange in Milestone 1 before selecting the concrete libp2p features and configuration.

## Consequences

- Go formatting, tests, vet and build are the baseline local and CI checks.
- The libp2p dependency and version will be pinned when the Milestone 1 adapter is introduced, after checking compatibility with the chosen Go baseline.
- Selecting libp2p does not select a discovery topology, relay policy, NAT strategy, Tor/I2P integration, identity scheme or application protocol.
- The module path is `github.com/Lord-Jakub/Acord`, matching the project owner's GitHub repository.

## Alternatives considered

Language and networking alternatives were not benchmarked in this setup task. The project owner's explicit choice resolves this decision; the Milestone 1 prototype will evaluate the chosen stack's fit, not reopen the language choice by default.
