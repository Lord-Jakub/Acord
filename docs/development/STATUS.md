# Development Status

**Last updated:** 2026-12-08
**Status:** Milestones 0 and 1 complete for the documented Linux development profile; Milestone 2 is next.
**Validation:** `GOCACHE=/tmp/acord-go-cache make check` passed on Linux (format check, all Go tests, vet and build). Tiddler validation checked 18 files and 42 links with no missing targets.
**Product sequence:** Prototype-first roadmap accepted in [ADR-003](../decisions/ADR-003-prototype-first-roadmap.md). Complete user identity and a usable single-server client, then a two-server slice; concentrate broad hardening in Milestone 5.

**Milestone 1 protocol:** Server identity, recovery and peer handshake are specified at `docs/protocols/server-identity-and-handshake-v1.md`. Identity/binding fixtures, two-node authenticated probe, endpoint identity stability, malformed hello, identity/policy rejection, unsupported protocol negotiation, probe mismatch, timeout, and disconnect behavior are tested.

**Milestone 1 keystore:** The portable Argon2id/AES-256-GCM format is implemented with a published deterministic fixture at `docs/architecture/test-vectors/server-keystore-v1.json`.

**Milestone 1 operator API:** The loopback-only liveness/readiness API at `docs/protocols/server-health-api-v1.md` is implemented and has response tests, including headers and shutdown states.

**Milestone 1 process contract:** CLI, config, bootstrap/reconnect behavior, peer-state storage, startup and shutdown are implemented against `docs/architecture/server-process-v1.md`. Tests cover command exit codes, ready startup, SIGTERM shutdown, passphrase-file validation and permanent/transient handshake retry classification.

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
- [x] Milestone 1 roadmap exit criteria and required protocol failure cases covered by tests.
- [ ] Broader platform matrix and Windows secure-file implementation; Windows is not a supported runtime target.

## Current milestone

**Milestone 1 — Server process and network-node foundation: complete.** The server can initialize/restore identity, load its encrypted key, validate v1 configuration, report health/readiness, listen over TCP, authenticate another local node, persist peer binding state and shut down on signals. Linux is the exercised runtime. This is a server/network foundation, not a user-facing application. The database, user registration and messaging remain future milestones.

## Recommended next work

1. Begin Milestone 2 by specifying user identity, proof of control and recovery, and selecting the minimum database profile in an ADR.
2. Implement local registration/authentication with only the migrations and persistence required for the prototype.
3. Follow with the usable single-server client and two-server networked journey; broad reliability and production hardening are Milestone 5.
4. Keep the supported runtime scope explicit: Linux is exercised; secure file ownership/locking currently relies on Unix primitives.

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
