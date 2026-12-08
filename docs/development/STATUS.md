# Development Status

**Last updated:** 2026-12-08
**Status:** Milestones 0–2 complete for the documented Linux development profile. Milestone 2 is the backend identity and local persistence foundation; Milestone 3 adds the user-facing account flow and client.
**Validation:** `GOCACHE=/tmp/acord-go-cache make check` passed on Linux before the latest documentation-only edits. Identity vectors, SQLite migration/constraints/backup-restore and config v1/v2 were covered. Latest source wiki validation checked 27 tiddlers and 82 resolving links; `git diff --check` passed.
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

**Milestone 3 — Usable single-server desktop and web clients: planning.** Milestone 2 is complete. The owner selected Wails v3 with a shared Svelte/TypeScript/Vite frontend, Linux first, desktop and web clients, no mobile requirement, local passphrase, one auto-joining community, text with edit/delete, a configurable 1 MiB default / 16 MiB hard message limit, and process-local sessions. Anyone can host the static web client; the owner will provide the official client. API traffic goes directly to selected Acord servers; desktop bundles its own assets. The UI should be strongly inspired by Discord's navigation and conversation layout. See [ADR-006](../decisions/ADR-006-go-desktop-and-web-client.md) and [the M3 plan](MILESTONE-3-PLAN.md). Do not implement remote client boundaries until their protocol documents are reviewed.

## Recommended next work

1. Run the Linux Wails v3 feasibility spike and verify whether the Go identity core can serve both native desktop and WebAssembly clients.
2. Specify client/server API, client key vault, community/messaging and avatar contracts; then implement a tested single-server conversation journey. Broad reliability and production hardening remain Milestone 5.
3. Keep the supported runtime scope explicit: Linux is exercised; secure file ownership/locking currently relies on Unix primitives.

## Open design work for later milestones

- Client-facing protocol serialization, routes, session lifecycle, avatar transfer and client-side protected key storage (specify for Milestone 3).
- User-key rotation, revocation, device delegation and root-key succession beyond the explicitly limited v1 shared-key model.
- Wails packaging/WebView support and Go/WebAssembly identity integration (validate during Milestone 3 planning).
- Community message ordering, edit/delete and retention semantics.
- E2E direct-message design and offline envelope lifecycle.
- Federation acknowledgements, retry and expiry guarantees.
- Discovery/DHT record format and anti-poisoning model.
