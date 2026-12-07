# Development Status

**Last updated:** 2026-12-07
**Status:** Milestone 0 engineering foundation established; Milestone 1 server/network implementation not started.

**Milestone 1 protocol:** Server identity, recovery and peer handshake are specified at `docs/protocols/server-identity-and-handshake-v1.md`. The project owner accepted the design; implementation and executable conformance tests remain pending.

**Milestone 1 keystore:** The project owner selected passphrase encryption at rest. The portable Argon2id/AES-256-GCM file format is specified in `docs/architecture/server-keystore-v1.md`.

**Milestone 1 operator API:** The project owner accepted the loopback-only liveness/readiness API at `docs/protocols/server-health-api-v1.md`.

**Milestone 1 process contract:** CLI, config, bootstrap/reconnect behavior, peer-state storage, startup and shutdown are specified at `docs/architecture/server-process-v1.md`.

## Current state

- [x] Preliminary project concept organized into an architecture overview.
- [x] AI-agent working rules documented in `AGENTS.md`.
- [x] Initial implementation order documented in `ROADMAP.md`.
- [x] Proposed repository/package structure documented.
- [x] Basic protocol catalogue and conceptual exchange flows documented.
- [x] ADR template added.
- [x] TiddlyWiki documentation workflow and starter tiddlers added.
- [x] Go module, minimal executable scaffold, Make targets and CI checks added.
- [x] Go and libp2p selected by project owner and recorded in ADR-001.
- [x] Canonical Go module path selected: `github.com/Lord-Jakub/Acord`.
- [ ] First server/network prototype implemented and tested.

## Current milestone

**Milestone 0 — Repository and engineering foundation: established.** The repository now has a buildable Go scaffold, local Make commands and GitHub Actions checks. It does not yet include a functioning server, database migrations, client, or running protocol implementation.

## Recommended next work

1. Implement the Milestone 1 process contract, encrypted identity keystore, health API and accepted handshake protocol.
2. Pin Go libp2p and serialization/keystore dependencies against the declared supported Go baseline; add executable conformance tests and two-node tests.
3. Decide initial storage before Milestone 2 and specify user identity and protocol security before implementing those contracts.

## Open decisions beyond Milestone 1

- User identity formats and cryptographic algorithms.
- User-key rotation, revocation, recovery and multi-device model.
- Initial database choice and supported deployment profiles.
- Client-facing protocol serialization and schemas.
- Client framework and browser/native networking boundary.
- Community message ordering, edit/delete and retention semantics.
- E2E direct-message design and offline envelope lifecycle.
- Federation acknowledgements, retry and expiry guarantees.
- Discovery/DHT record format and anti-poisoning model.
