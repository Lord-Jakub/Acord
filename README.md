# A³cord — AI Agent Project Pack

**Project:** A³cord  
**Public name:** Acord  
**Status:** Milestones 0–2 complete; Milestone 2 provides the user identity and SQLite account foundation. Milestone 3 adds Wails v3 desktop and self-hostable web clients with local key custody and account API.
**Document set version:** 0.2

Acord is a proposed decentralized, federated communication platform inspired by Discord. People should be able to operate independent servers; users should control portable cryptographic identities; and communities should manage their own membership, content and moderation without a central authority.

The repository includes an operable single-server process, recoverable server identity, encrypted keystore, local health API, authenticated v1 peer handshake, and an in-process user identity/registration core backed by SQLite. User keys remain caller-controlled; durable client key storage, remote account sessions, avatar transfer and the usable client are Milestone 3 work. The accepted client direction is a standalone Wails v3 desktop app and an independently hostable web build; runtime API traffic goes directly to the chosen Acord server. It is not yet a user-facing communication platform or a finished protocol suite.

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

The project owner has selected Go/libp2p (ADR-001), SQLite for prototype storage (ADR-005), the prototype-first product sequence (ADR-003), and the Wails v3 desktop/shared web client direction (ADR-006). Server identity is specified in `docs/protocols/server-identity-and-handshake-v1.md`; the accepted user identity and registration core is specified in `docs/protocols/user-identity-v1.md` and ADR-004. The initial SQLite account schema and migration contract is specified in `docs/architecture/user-storage-sqlite-v1.md`. Discovery records and federation migration semantics remain open until their roadmap phase.

## Development quick start

Install Go 1.26 or newer and GNU Make. Run `make check` for formatting, tests, vet and build. Initialize a server identity with `go run ./cmd/acord-server identity init --keystore ./server.key`, save the displayed recovery words offline, then create a config v2 from the example in [development setup](docs/development/SETUP.md) and start it with `go run ./cmd/acord-server run --config ./server.json`. Automated startup uses an owner-only passphrase file. `golangci-lint` is available in CI through the pinned GitHub Action; it is not required for local checks.

Agents must not silently turn a candidate into a binding decision. Go and libp2p are now accepted choices; other candidate technologies remain undecided. Record important choices in an Architecture Decision Record (ADR).

## Documentation model

Markdown documents in this repository are the canonical, reviewable specifications. TiddlyWiki is used as a browsable, interlinked knowledge layer. Tiddlers should point to the canonical Markdown specifications and relevant code; they must not become a conflicting second protocol specification. See [`docs/wiki/README.md`](docs/wiki/README.md).


