# Development Status

**Last updated:** 2026-12-08
**Status:** Milestones 0 and 1 complete; Milestone 2 identity and local persistence core implemented for the documented Linux development profile. Remote client API and usable client remain future work.
**Validation:** `GOCACHE=/tmp/acord-go-cache make check` passed on Linux (format, all tests including loopback server/network integration, vet and build). The identity derivation and proof vectors, SQLite migration/constraints/backup-restore, config v1/v2 and TiddlyWiki title/link checks pass; JSON parsing and `git diff --check` pass. The source wiki has 24 tiddlers and 65 resolving links.
**Product sequence:** Prototype-first roadmap accepted in [ADR-003](../decisions/ADR-003-prototype-first-roadmap.md). Complete user identity and a usable single-server client, then a two-server slice; concentrate broad hardening in Milestone 5.
**Milestone 2 decisions:** SQLite is selected in [ADR-005](../decisions/ADR-005-sqlite-prototype-storage.md). User identity, recovery and local account semantics are specified in [user-identity-v1.md](../protocols/user-identity-v1.md) and accepted in ADR-004; the minimum durable schema and adapter behavior are specified in [user-storage-sqlite-v1.md](../architecture/user-storage-sqlite-v1.md).
**Milestone 2 scope audit:** [Completion review](MILESTONE-2-COMPLETION-REVIEW.md) documents the implemented backend boundary and the remaining owner decisions about milestone scope, avatar support and durable client key custody.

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
- [x] Milestone 2 user identity derivation/recovery, signed registration/login core, SQLite v1 migrations and local account/profile persistence implemented against the accepted contracts.
- [x] Config v2 initializes and locks SQLite before server readiness; config v1 remains supported.
- [ ] Broader platform matrix and Windows secure-file implementation; Windows is not a supported runtime target.

## Current milestone

**Milestone 2 — User identity and minimum persistence: core implemented.** The server can initialize/migrate a private SQLite account database; the in-process identity library and account service support recovery, signed registration/login, local profile lookup/update and persisted accounts. Milestone 1 remains complete. No client-facing registration/login transport or client-side key-vault persistence is implemented; specify those before the usable client milestone.

## Recommended next work

1. Specify the client/server registration, authentication, session and avatar binding before exposing the implemented identity core to a remote client.
2. Specify client-side secure key storage/import/export before persisting identity keys in a usable client.
3. Use those contracts to build the usable single-server client journey, then the two-server prototype; broad reliability and production hardening remain Milestone 5.
4. Keep the supported runtime scope explicit: Linux is exercised; secure file ownership/locking currently relies on Unix primitives.

## Open decisions for later milestones

- Client-facing protocol serialization, routes, sessions and avatar transfer (specify before Milestone 3 remote client API).
- Client-side encrypted key-vault format and platform secure-storage integration.
- User-key rotation, revocation, device delegation and root-key succession beyond the explicitly limited v1 shared-key model.
- Client framework and browser/native networking boundary.
- Community message ordering, edit/delete and retention semantics.
- E2E direct-message design and offline envelope lifecycle.
- Federation acknowledgements, retry and expiry guarantees.
- Discovery/DHT record format and anti-poisoning model.
