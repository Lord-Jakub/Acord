# Milestone 2 Completion Review

**Reviewed:** 2026-12-08
**Review type:** Documentation and implementation-scope audit
**Status:** Complete. The project owner confirmed the backend identity and local persistence boundary for Milestone 2.

## Review summary

The accepted identity and SQLite contracts have corresponding implementations, focused tests, architecture/protocol documentation and TiddlyWiki module entries. The server initializes and owns the SQLite account store; identity derivation/recovery and signed registration/login proofs are implemented as in-process packages.

Milestone 2 is not a user-usable identity flow. There is no client, durable client-side key vault, remote registration/login API or session lifecycle. The profile model includes an avatar reference and the proof format can bind an avatar digest, but the account service rejects avatar-bearing registration and does not upload, store or serve avatar bytes. The owner has assigned these client-facing capabilities to Milestone 3.

## Contract-to-code audit

| Area | Canonical documentation | Current implementation | Assessment |
|---|---|---|---|
| User root key and stable ID | `docs/protocols/user-identity-v1.md`, ADR-004 | `internal/useridentity` | Implemented and covered by deterministic vectors. Recovery phrase is returned to the caller; no persistent client storage exists. |
| Registration and login proofs | Identity v1 protocol | `internal/useridentity`, `internal/useraccount` | Implemented in-process. Login returns an application principal, not a remote session. |
| Local username/profile | Identity v1 protocol and SQLite v1 storage contract | `internal/useraccount`, SQLite adapter | Username, display name and bio are persisted and mutable. Avatar reference is nullable but cannot currently be set through the service. |
| Account persistence | SQLite v1 storage contract, ADR-005 | `internal/adapters/storage/sqlite` | Versioned migration, constraints, account operations and backup are implemented. |
| Server startup integration | Server process v1 | Config v2 and `cmd/acord-server` | Database opens/migrates before readiness; config v1 remains supported. |
| Client custody and remote API | Deferred by identity spec and assigned to Milestone 3 by owner decision | No implementation | Correctly outside Milestone 2; specify and implement with the usable client. |
| Avatar bytes and serving | Identity spec defines media constraints but defers the API binding | Service rejects non-null avatar digest; no media adapter | Correctly outside Milestone 2; implement in Milestone 3. |

## Documentation completeness

Canonical behavior is documented in the identity protocol, SQLite storage contract, server-process contract and accepted ADRs. Code/module tiddlers exist for identity, account service and SQLite storage and link back to canonical documents. Roadmap and status describe the prototype-first ordering.

The key documentation gap was milestone scope: status called the Milestone 2 core implemented, while the exit criteria and accepted profile could also be read as requiring durable user-side keys and an avatar-capable profile. The owner decision now resolves that ambiguity. No undocumented remote API or session behavior should be inferred from the in-process service.

## Owner decisions and resolution

These are scope decisions, not missing cryptographic or database design choices. The identity derivation, proof format, local account schema, username rules, no-server-password/no-email policy and SQLite profile are already accepted.

1. **Milestone boundary — resolved:** Milestone 2 closes with the in-process identity/account service and SQLite persistence. The user-facing account flow is Milestone 3.
2. **Avatar timing — resolved:** Avatar upload and serving are Milestone 3 work.
3. **Key-at-rest timing — resolved:** Caller-managed recovery material and in-memory key use are sufficient for Milestone 2. Durable client-side key storage belongs to Milestone 3.

## Accepted scope

Milestone 2 is the server-side identity and account foundation. The avatar profile field remains reserved and unset until the Milestone 3 API is implemented. Milestone 3 must specify and implement remote registration/login, session lifecycle, durable client key custody/recovery and avatar upload/serving as part of the usable client journey.

## Review limits

This review audited repository documentation against the current source layout and implementation. It did not change protocol semantics or run the Go test suite. Existing validation results are recorded in `docs/development/STATUS.md`.
