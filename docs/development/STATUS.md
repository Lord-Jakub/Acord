# Development Status

**Last updated:** 2026-12-07
**Status:** Milestone 0 established; Milestone 1 implementation in progress.

**Milestone 1 protocol:** Server identity, recovery and peer handshake are specified at `docs/protocols/server-identity-and-handshake-v1.md`. The identity derivation/binding vector and a successful two-node authenticated probe are implemented and tested. Full negative protocol conformance coverage remains pending.

**Milestone 1 keystore:** The portable Argon2id/AES-256-GCM format is implemented with a published deterministic fixture at `docs/architecture/test-vectors/server-keystore-v1.json`.

**Milestone 1 operator API:** The loopback-only liveness/readiness API at `docs/protocols/server-health-api-v1.md` is implemented and has response tests.

**Milestone 1 process contract:** CLI, config, bootstrap/reconnect behavior, peer-state storage, startup and shutdown are implemented in the Unix development environment against `docs/architecture/server-process-v1.md`. Broader lifecycle and failure-path conformance tests remain.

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
- [x] Server identity, encrypted keystore, strict config and health API implemented.
- [x] Two local libp2p TCP nodes authenticate, probe and persist each other's binding.
- [ ] Full process/protocol failure-path conformance tests and supported platform matrix.

## Current milestone

**Milestone 1 — Server process and network-node foundation: in progress.** The server can initialize/restore identity, load its encrypted key, validate v1 configuration, report health/readiness, listen over TCP, authenticate another local node, persist peer binding state and shut down on signals. The user-facing application, database and messaging are not implemented.

## Recommended next work

1. Complete Milestone 1 conformance tests for malformed messages, signature/peer mismatch, protocol rejection, timeout/disconnect, policy, shutdown and process exit codes.
2. Decide and document supported operating systems; current secure file locking/ownership implementation uses Unix primitives.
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
