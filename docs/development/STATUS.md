# Development Status

**Last updated:** 2026-12-10
**Status:** Milestones 0–3 are implemented for the documented Linux development profile. Milestone 4 implementation is complete: authenticated peer discovery, signed profile federation, remote membership/profile/message persistence, API v2 scoped authorization, the cross-server client flow and message/profile UI are implemented. The client exposes community joining, switching and removing local server-list entries in the server rail and resolves verified remote member profiles in local sessions. Independent process tests cover three-node transitive discovery, joins in both A-to-B and B-to-A directions without bootstrap connections, community-only message storage, community restart/history persistence and route-policy rejection. Milestone 5 is active; its first operational slice adds a documented, private SQLite backup command. The owner selected synchronous federation hardening for M5 and deferred durable federation queues; community message locality remains unchanged. Interactive browser/Wails review and live federated WebSocket reconnect verification remain validation follow-ups.
**Validation:** `GOCACHE=/tmp/acord-go-cache make check` passes on Linux (full Go tests, vet and server build, including the independent-process test); `npm run check` and `npm run build` pass for the frontend, including the identity WASM build; `git diff --check` passes. The Milestone 3 browser journey was verified in headless Chromium. The Wails shell and Milestone 4 UI have not been interactively exercised.
**Product sequence:** Prototype-first roadmap accepted in [ADR-003](../decisions/ADR-003-prototype-first-roadmap.md). Complete user identity and a usable single-server client, then a two-server slice; concentrate broad hardening in Milestone 5.
**Milestone 2 decisions:** SQLite is selected in [ADR-005](../decisions/ADR-005-sqlite-prototype-storage.md). User identity, recovery and local account semantics are specified in [user-identity-v1.md](../protocols/user-identity-v1.md) and accepted in ADR-004; the minimum durable schema and adapter behavior are specified in [user-storage-sqlite-v1.md](../architecture/user-storage-sqlite-v1.md).
**Milestone 2 scope decision:** The project owner confirmed that the in-process identity/account service and SQLite persistence complete Milestone 2. Caller-managed recovery and in-memory key use are sufficient here. Durable client key storage, remote registration/login and sessions, and avatar transfer are Milestone 3 work. See the [completion review](MILESTONE-2-COMPLETION-REVIEW.md) and [ADR-004](../decisions/ADR-004-user-identity-and-account-model.md).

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

**Milestone 5 — Robustness and production foundations: active.** The first slice exposes the SQLite adapter's consistent backup operation through `acord-server database backup`, and documents restoration. Per [ADR-008](../decisions/ADR-008-milestone-5-synchronous-hardening.md), M5 hardens existing synchronous federation and message history recovery; it adds no server-to-server queue and does not replicate community content. Milestone 4's interactive browser/Wails and live event reconnect checks remain follow-ups. See the [Milestone 5 plan](MILESTONE-5-PLAN.md), [robustness specification](MILESTONE-5-ROBUSTNESS-SPEC.md), [server operations runbook](SERVER-OPERATIONS.md), and [Milestone 4 plan](MILESTONE-4-PLAN.md).

## Recommended next work

1. Add end-to-end backup/restore integration tests, including restart from a restored database and WAL sidecar handling.
2. Verify resource-limit boundaries and synchronous federation failure recovery; M5 requirements and test cases are in the [robustness specification](MILESTONE-5-ROBUSTNESS-SPEC.md).
3. Verify federated WebSocket disconnect/reconnect/history recovery interactively and keep platform support explicit: Linux is exercised and Unix primitives currently govern secure file ownership/locking. DHT discovery, public bootstrap infrastructure, NAT traversal and relay fallback remain later roadmap work.

## Open design work for later milestones

- User-key rotation, revocation, device delegation and root-key succession beyond the explicitly limited v1 shared-key model.
- E2E direct-message design and offline envelope lifecycle.
- Durable federation queues, acknowledgements, retry and expiry guarantees remain deferred under ADR-008 until a concrete event class requires them.
- Discovery/DHT record format and anti-poisoning model.
