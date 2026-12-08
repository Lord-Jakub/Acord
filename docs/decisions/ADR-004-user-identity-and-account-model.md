# ADR-004: User identity and account model

- **Status:** Accepted
- **Date:** 2026-12-08
- **Decision owners:** Project owner

## Context

Milestone 2 needs a user identity that survives username changes and home-server moves, while servers must not own users' private keys. The project owner approved a client-held cryptographic identity, shared across devices that possess the key, with a mutable local delivery handle.

## Decision

- Generate a random 256-bit identity entropy value on the client and represent recovery using a 24-word English BIP-39 mnemonic.
- Derive a user Ed25519 root key using HKDF-SHA-256 with the domain string `acord/user-identity/v1`; derive the stable `acord:usr1:` user ID from the root public key as specified in `docs/protocols/user-identity-v1.md`.
- The private key and recovery mnemonic remain user-controlled and never go to the server. Devices use the same root key in v1; there is no per-device identity or independent device revocation.
- A root-key replacement creates a new user ID in v1. Identity succession is future protocol work.
- Treat `<username>@<home_server_id>` as a mutable delivery handle, not identity. Username is unique on one home server; the home server owns the local account/profile mapping.
- Registration is server-configurable as open or closed and defaults to open for local development.
- The initial profile contains a local username, optional display name, bio and avatar reference. Email is omitted. Servers do not store account passwords; any passphrase is local key-unlock/backup protection only.
- Authenticate registration and login with short-lived, single-use signed challenges. User and server challenge signatures use separate domain-separated Ed25519 inputs.

## Consequences

- User identity creation/recovery is independent of database records and usernames.
- Loss of all key copies and the recovery mnemonic is unrecoverable; compromise permits impersonation.
- A server cannot globally enforce one home server per identity until a later location/migration protocol exists. The prototype only enforces uniqueness within each local server.
- Client storage and client/server transport/session bindings require their own specification before a user-facing client API is implemented.
- The core profile is accepted for Milestone 2; transport routes, session tokens and avatar upload framing are deferred to the client/server API specification.

## Project-owner scope decision — 2026-12-08

- Milestone 2 is complete with the in-process identity/account service and SQLite persistence. Returning recovery material to the caller and holding the key in caller-owned memory is sufficient for this backend-foundation milestone; durable client key storage is deferred to Milestone 3.
- Remote registration/login, session lifecycle and avatar upload/serving are Milestone 3 requirements and must be specified before their client/server boundary is implemented.
- The avatar field remains optional and unset in the Milestone 2 service. Its inclusion in the accepted profile model does not imply that upload or serving is implemented.

## Alternatives considered

- Deriving the identity key from a password, username, email or server data was rejected because those inputs are guessable, mutable or controlled by others.
- Storing a user's private key or account password on the home server was rejected because the server must not own user identity credentials.
- Making username or home-server name the global identity was rejected because both can change.
- Per-device delegated keys and root-key succession were deferred to avoid delaying the prototype; v1 explicitly documents the resulting shared-key and key-loss limitations.
