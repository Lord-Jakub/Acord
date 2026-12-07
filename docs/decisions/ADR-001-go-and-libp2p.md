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
- Milestone 1 pins `github.com/libp2p/go-libp2p v0.52.0`, whose module declares Go 1.26.0. The project is tested in the implementation environment using Go 1.27.4; a Go 1.26 toolchain run has not yet been performed.
- The v1 process explicitly enables libp2p's TCP transport and disables other default transports because the process contract supports literal IPv4/IPv6 plus TCP only.
- Deterministic CBOR uses `github.com/fxamacker/cbor/v2 v2.10.0`; BIP-39 uses `github.com/tyler-smith/go-bip39 v1.1.0`; HKDF and Argon2id use `golang.org/x/crypto v0.60.0`; hidden terminal input uses `golang.org/x/term v0.48.0`.
- `go-libp2p` brings a broad transitive module graph even though the v1 adapter enables only TCP. The upstream stack supplies authenticated transport, stream negotiation and resource management; keeping those security-sensitive components upstream is preferred over a custom partial libp2p composition.
- Selecting libp2p does not select a discovery topology, relay policy, NAT strategy, Tor/I2P integration, identity scheme or application protocol.
- The module path is `github.com/Lord-Jakub/Acord`, matching the project owner's GitHub repository.

## Alternatives considered

Language and networking alternatives were not benchmarked in this setup task. The project owner's explicit choice resolves this decision; the Milestone 1 prototype validated a two-node TCP exchange and did not reopen the language choice.
