# Development Status

**Last updated:** 2026-12-09
**Status:** Milestones 0–2 complete for the documented Linux development profile. Milestone 3 implementation is complete for the single-server vertical slice: client/server API and storage, avatars, shared desktop/web UI, browser vault/cache, and the Linux desktop vault file are implemented. API/storage tests and an interactive headless browser journey cover two-user chat, avatar lifecycle, server restart/relogin, and offline cached reading. Interactive Wails UI verification remains.
**Validation:** `GOCACHE=/tmp/acord-go-cache make check` passes on Linux (full Go tests, vet and server build, including the localhost process test); `npm run check` and `npm run build` pass for the frontend; the identity WASM build runs as part of the frontend build; `GOCACHE=/tmp/acord-go-cache go build -tags production ./client/desktop` compiles the Linux Wails shell. `git diff --check` passes. Headless Chromium verified the browser journey. The Wails shell has not been interactively exercised.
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

**Milestone 3 — Usable single-server desktop and web clients: implementation complete; Wails UI verification remains.** Implemented: config v3/API listener, SQLite schema v2 community/channel/message/avatar persistence, signed remote registration/login and in-memory sessions, profile and avatar editing, message edit/delete/history/pagination, live WebSocket events with history catch-up, encrypted identity vault/cache with LRU/size limits, Go WASM identity module, shared Discord-inspired Svelte client, static web build, Wails v3 Linux shell and stopped-server owner-claim command. API/storage tests and headless Chromium cover two registered users, avatar upload/replacement/deletion, live chat, server restart/relogin, persisted history, and offline cached reads. The interactive journey in the Wails shell remains unverified. Build and operational guidance is in [Client Setup](CLIENT-SETUP.md); see also [system design](../architecture/milestone-3-system-design.md), [M3 plan](MILESTONE-3-PLAN.md), [ADR-006](../decisions/ADR-006-go-desktop-and-web-client.md).

## Recommended next work

1. Perform the documented interactive two-user journey in the Wails Linux app, including server restart, reconnect/history catch-up, offline cached reads, and avatar persistence. The static web journey has been verified in headless Chromium.
2. Keep the supported runtime scope explicit: Linux is exercised; secure file ownership/locking currently relies on Unix primitives. Broad reliability and production hardening remain Milestone 5.
3. Then review the proposed [Milestone 4 plan](MILESTONE-4-PLAN.md) and four linked protocol drafts, resolve their open home-profile/admission and community-profile decisions, then start the two-server implementation. Client work includes visible chat avatars and opening a user's profile from their name or avatar. Server federation starts from operator-configured peers; the client still selects/enters a community endpoint. A user-facing bootstrap list with automatic community connections and broader discovery are Milestone 7 work.

## Open design work for later milestones

- User-key rotation, revocation, device delegation and root-key succession beyond the explicitly limited v1 shared-key model.
- E2E direct-message design and offline envelope lifecycle.
- Federation acknowledgements, retry and expiry guarantees.
- Discovery/DHT record format and anti-poisoning model.
