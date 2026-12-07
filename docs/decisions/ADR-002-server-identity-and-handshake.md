# ADR-002: Recoverable server identity and open peer handshake

- **Status:** Accepted
- **Date:** 2026-12-07
- **Decision owners:** Project owner

## Context

Milestone 1 needs a stable Acord server identity that is distinct from the network identity used to route a connection. The owner wants identity recovery after losing access to a machine, global identity creation without a central allocator, and peers to be able to identify themselves by default unless local policy says otherwise.

## Decision

- Use a random 256-bit secret represented by a 24-word English BIP-39 recovery mnemonic to derive the Acord Ed25519 root identity key according to the profile in `docs/protocols/server-identity-and-handshake-v1.md`.
- Derive `server_id` from a domain-separated SHA-256 digest of the root public key, encoded as `acord:srv1:` plus lowercase unpadded base32.
- Keep the transport identity key separate. The root key signs a versioned, expiring binding to the transport identity.
- Admit valid identity handshakes by default. Local denylist/allowlist policy may change admission. Handshake success grants no application authorization.
- Encrypt the root identity key and separate libp2p host key at rest in a portable v1 keystore using Argon2id and AES-256-GCM as specified in `docs/architecture/server-keystore-v1.md`.
- Treat `docs/protocols/server-identity-and-handshake-v1.md` as the implementation-independent v1 protocol contract.

## Consequences

- Independent implementations must follow the exact key derivation, CBOR representation, signature input, framing, state machine, errors and limits in the protocol document.
- A server owner can restore the same `server_id` from the recovery mnemonic and bind it to a new transport identity.
- A finite decentralized identifier cannot mathematically guarantee collision-free allocation; the 256-bit self-certifying hash makes accidental collisions negligible without a global registry.
- Recovery secret theft permits impersonation. Loss of both machine key and recovery phrase is permanent. Root key compromise requires retiring the identity in v1.
- Open admission requires strict resource limits and separate authorization for every later operation.

## Alternatives considered

- Human-chosen passphrase as identity entropy: rejected because its entropy cannot be assumed and it does not provide collision-free global allocation.
- Central server-ID registry: rejected because it creates a global authority and availability dependency.
- Reusing libp2p Peer ID as `server_id`: rejected because transport identity and application identity have different lifecycle and scope.
- Trusting any successfully connected peer with application data: rejected; connection identity is not authorization.
