# Development Status

**Last updated:** 2026-12-08
**Status:** Milestones 0 and 1 complete for the documented Linux development profile. Milestone 2 identity/storage decisions and implementation contracts are accepted; implementation is next.
**Validation:** `GOCACHE=/tmp/acord-go-cache make check` passed on Linux before this documentation-only spec update. The user identity derivation, CBOR payload and signature vectors were independently verified with `GOCACHE=/tmp/acord-go-cache go run /tmp/validate-user-fixture.go`. SQLite v1 DDL executed successfully in an in-memory SQLite database. The source tiddler title/link check passes (22 tiddlers, 58 links, no unresolved links or duplicate titles); JSON parsing and `git diff --check` pass.
**Product sequence:** Prototype-first roadmap accepted in [ADR-003](../decisions/ADR-003-prototype-first-roadmap.md). Complete user identity and a usable single-server client, then a two-server slice; concentrate broad hardening in Milestone 5.
**Milestone 2 decisions:** SQLite is selected in [ADR-005](../decisions/ADR-005-sqlite-prototype-storage.md). User identity, recovery and local account semantics are specified in [user-identity-v1.md](../protocols/user-identity-v1.md) and accepted in ADR-004; the minimum durable schema and adapter behavior are specified in [user-storage-sqlite-v1.md](../architecture/user-storage-sqlite-v1.md).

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
- [x] Milestone 2 SQLite and user identity decisions recorded in ADRs; identity and storage contracts with deterministic vectors prepared for implementation.
- [ ] Broader platform matrix and Windows secure-file implementation; Windows is not a supported runtime target.

## Current milestone

**Milestone 1 — Server process and network-node foundation: complete.** The server can initialize/restore identity, load its encrypted key, validate v1 configuration, report health/readiness, listen over TCP, authenticate another local node, persist peer binding state and shut down on signals. Linux is the exercised runtime. This is a server/network foundation, not a user-facing application. The database, user registration and messaging remain future milestones.

## Recommended next work

1. Implement user key derivation/recovery, local registration/authentication services and the minimum SQLite schema/migrations against the accepted spec.
2. Add focused conformance tests for the public identity, server-challenge and user-proof vectors.
3. Specify the client/server transport/session/avatar binding before exposing the identity core to a remote client in Milestone 3.
4. Follow with the usable single-server client and two-server networked journey; broad reliability and production hardening are Milestone 5.
5. Keep the supported runtime scope explicit: Linux is exercised; secure file ownership/locking currently relies on Unix primitives.

## Open decisions for later milestones

- Client-facing protocol serialization, routes, sessions and avatar transfer (specify before Milestone 3 remote client API).
- User-key rotation, revocation, device delegation and root-key succession beyond the explicitly limited v1 shared-key model.
- Client framework and browser/native networking boundary.
- Community message ordering, edit/delete and retention semantics.
- E2E direct-message design and offline envelope lifecycle.
- Federation acknowledgements, retry and expiry guarantees.
- Discovery/DHT record format and anti-poisoning model.
