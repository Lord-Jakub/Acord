# Milestone 2 Completion Review

**Reviewed:** 2026-12-08
**Review type:** Documentation and implementation-scope audit
**Status:** Backend identity and local persistence core implemented; full milestone completion depends on the scope decisions below.

## Review summary

The accepted identity and SQLite contracts have corresponding implementations, focused tests, architecture/protocol documentation and TiddlyWiki module entries. The server initializes and owns the SQLite account store; identity derivation/recovery and signed registration/login proofs are implemented as in-process packages.

This is not yet a user-usable identity flow. There is no client, durable client-side key vault, remote registration/login API or session lifecycle. The profile model includes an avatar reference and the proof format can bind an avatar digest, but the account service rejects avatar-bearing registration and does not upload, store or serve avatar bytes. These boundaries are mentioned in the specs and status page, but the roadmap's Milestone 2 completion label can be read as claiming more than the current behavior provides.

## Contract-to-code audit

| Area | Canonical documentation | Current implementation | Assessment |
|---|---|---|---|
| User root key and stable ID | `docs/protocols/user-identity-v1.md`, ADR-004 | `internal/useridentity` | Implemented and covered by deterministic vectors. Recovery phrase is returned to the caller; no persistent client storage exists. |
| Registration and login proofs | Identity v1 protocol | `internal/useridentity`, `internal/useraccount` | Implemented in-process. Login returns an application principal, not a remote session. |
| Local username/profile | Identity v1 protocol and SQLite v1 storage contract | `internal/useraccount`, SQLite adapter | Username, display name and bio are persisted and mutable. Avatar reference is nullable but cannot currently be set through the service. |
| Account persistence | SQLite v1 storage contract, ADR-005 | `internal/adapters/storage/sqlite` | Versioned migration, constraints, account operations and backup are implemented. |
| Server startup integration | Server process v1 | Config v2 and `cmd/acord-server` | Database opens/migrates before readiness; config v1 remains supported. |
| Client custody and remote API | Explicitly deferred by identity spec and STATUS | No implementation | Correctly absent if these belong to the usable-client milestone; otherwise this is remaining Milestone 2 work. |
| Avatar bytes and serving | Identity spec defines media constraints but defers the API binding | Service rejects non-null avatar digest; no media adapter | Explicitly incomplete and needs a scope decision. |

## Documentation completeness

Canonical behavior is documented in the identity protocol, SQLite storage contract, server-process contract and accepted ADRs. Code/module tiddlers exist for identity, account service and SQLite storage and link back to canonical documents. Roadmap and status describe the prototype-first ordering.

The key documentation gap was milestone scope: status called the Milestone 2 core implemented, while the exit criteria and accepted profile could also be read as requiring user-retained keys and an avatar-capable profile. This review records the exact implementation boundary. No undocumented remote API or session behavior should be inferred from the in-process service.

## Owner decisions needed

These are scope decisions, not missing cryptographic or database design choices. The identity derivation, proof format, local account schema, username rules, no-server-password/no-email policy and SQLite profile are already accepted.

1. **Milestone boundary:** Is Milestone 2 complete when identity/account/storage work behind an in-process service is implemented, with client key custody, remote API and sessions assigned to Milestone 3? Or must Milestone 2 include a user-operable registration/login slice?
2. **Avatar timing:** The accepted initial profile includes an avatar, but there is no image path. Should avatars be implemented now (which requires a defined upload/read API and storage/serving behavior), or should profile avatars be explicitly deferred to the Milestone 3 client/API slice?
3. **Key-at-rest timing:** Is returning the recovery phrase once and keeping the key in caller-owned memory sufficient for Milestone 2, with encrypted/platform client storage designed for Milestone 3? Or should a selected client platform and durable key-vault contract be included before Milestone 2 can close?

## Recommended resolution

To preserve the accepted prototype-first roadmap, define Milestone 2 as the server-side identity and account foundation and close it with the existing in-process service and SQLite implementation. Assign remote registration/login, session lifecycle, durable client key custody and avatar transfer to Milestone 3, where they can be specified and implemented as part of the usable client journey. Under this resolution, update the roadmap exit criteria to describe the backend boundary precisely and keep the avatar profile field reserved/empty until its API is implemented.

If the owner instead wants Milestone 2 to produce a user-usable account journey, its scope must expand to include a client platform, secure key storage/import/recovery UX, client/server transport and sessions, and avatar upload/serving (if avatars remain required). Those are substantial cross-boundary contracts and should be specified before implementation.

## Review limits

This review audited repository documentation against the current source layout and implementation. It did not change protocol semantics or run the Go test suite. Existing validation results are recorded in `docs/development/STATUS.md`.
