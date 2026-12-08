# A³cord — AI Agent Project Pack

**Project:** A³cord  
**Public name:** Acord  
**Status:** Milestone 1 server and network-node foundation complete for the documented Linux development profile; broader application features remain planned
**Document set version:** 0.2

Acord is a proposed decentralized, federated communication platform inspired by Discord. People should be able to operate independent servers; users should control portable cryptographic identities; and communities should manage their own membership, content and moderation without a central authority.

The repository includes an operable single-server process, recoverable server identity, encrypted keystore, local health API and authenticated v1 peer handshake. It is not yet a user-facing communication platform or a finished protocol suite.

## Read these documents first

1. [`AGENTS.md`](AGENTS.md) — mandatory working rules for coding and documentation agents.
2. [`docs/architecture/overview.md`](docs/architecture/overview.md) — project goals, logical architecture, trust boundaries and current assumptions.
3. [`ROADMAP.md`](ROADMAP.md) — ordered implementation plan and milestone exit criteria.
4. [`docs/architecture/project-structure.md`](docs/architecture/project-structure.md) — proposed repository layout and package boundaries.
5. [`docs/protocols/README.md`](docs/protocols/README.md) — protocol catalogue, shared rules and implementation order.
6. [`docs/development/STATUS.md`](docs/development/STATUS.md) — current documentation and implementation status.

## Important architecture principles

- Keep user identity, a user's current home server, and the network route to that server separate.
- A user has one home server at a time, but their cryptographic identity is not owned by that server.
- A server is a community, a network node, and a registration/storage provider for its own users.
- A community server is authoritative for its own community's channels and message history.
- A user's home server provides persistent user data, direct-message inbox storage and notification storage.
- Servers federate directly where possible; relays and decentralized discovery are supporting infrastructure, not central authorities.
- Protocols must be documented and versioned independently from their transport.
- Prefer proven cryptographic and networking components. Do not design custom cryptography.

## Decision status

The project owner has selected Go and libp2p; see [ADR-001](docs/decisions/ADR-001-go-and-libp2p.md). The server identity and first peer handshake are specified in `docs/protocols/server-identity-and-handshake-v1.md`. The project owner has also accepted the prototype-first product sequence in [ADR-003](docs/decisions/ADR-003-prototype-first-roadmap.md): build user identity, base protocols and a usable client before broad hardening. Storage, user identity details, discovery records, migration semantics and client framework remain open decisions until specified or decided.

## Development quick start

Install Go 1.26 or newer and GNU Make. Run `make check` for formatting, tests, vet and build. Initialize a server identity with `go run ./cmd/acord-server identity init --keystore ./server.key`, save the displayed recovery words offline, then create a v1 config from the example in [development setup](docs/development/SETUP.md) and start it with `go run ./cmd/acord-server run --config ./server.json`. Automated startup uses an owner-only passphrase file. `golangci-lint` is available in CI through the pinned GitHub Action; it is not required for local checks.

Agents must not silently turn a candidate into a binding decision. Go and libp2p are now accepted choices; other candidate technologies remain undecided. Record important choices in an Architecture Decision Record (ADR).

## Documentation model

Markdown documents in this repository are the canonical, reviewable specifications. TiddlyWiki is used as a browsable, interlinked knowledge layer. Tiddlers should point to the canonical Markdown specifications and relevant code; they must not become a conflicting second protocol specification. See [`docs/wiki/README.md`](docs/wiki/README.md).


