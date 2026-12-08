# Acord User Identity and Registration Core v1

- **Version:** 1
- **Status:** Accepted Milestone 2 identity profile
- **Implementation:** In-process identity, proof and account-service core is implemented; client/server transport and local key-vault persistence are not.
- **Implemented subset limitation:** Avatar digests are part of the proof format, but the current local service rejects avatar uploads until a separately specified image-transfer adapter can verify and store the bytes.
- **Scope:** User key generation/recovery, stable user IDs, server-local accounts, proof of key control, login semantics and the initial profile model
- **Transport binding:** Client-facing HTTP/WebSocket routes, session-token representation and avatar upload transport are specified separately before the Milestone 3 client implementation. This document fixes the identity and proof semantics those bindings MUST preserve.
- **Related:** [server identity and handshake](server-identity-and-handshake-v1.md), [server keystore](../architecture/server-keystore-v1.md), [ADR-004](../decisions/ADR-004-user-identity-and-account-model.md)

## 1. Goals and non-goals

A user identity is controlled by a cryptographic key held by the user. A home server stores the public key and a local account, but never receives or stores the user's private key. Usernames and home-server locations are mutable delivery information; neither is the global user identity.

V1 defines one root signing key per user. Any device holding that same private key can act as the user. V1 does not define independently revocable devices, delegated device keys, identity succession after root-key replacement, email, password-based server authentication, or direct-message encryption.

## 2. Terminology and encoding

- **Root key:** The user's Ed25519 signing key pair. The private key is controlled by the user; its public key identifies the v1 identity.
- **User ID:** A self-certifying identifier derived from the root public key.
- **Home server:** The Acord server currently providing the user's local account and profile. Its `server_id` is the server identity defined by the peer protocol.
- **Handle:** The mutable delivery address made from a server-local username and home server.
- **Registration challenge:** A short-lived, single-use server nonce bound to a specific registration intent.

Unsigned integers in proof payloads are CBOR unsigned integers. Signed CBOR MUST use RFC 8949 core deterministic encoding. Public keys, nonces, challenge IDs and signatures are CBOR byte strings, not text encodings. Where JSON bindings are used, byte strings are unpadded base64url (RFC 4648 URL alphabet); all other strings are UTF-8.

## 3. User key generation and recovery

1. Generate exactly 32 bytes of entropy using the operating system's cryptographically secure random-number generator. Entropy MUST NOT come from a password, username, server name, device identifier, timestamp or other public/guessable input.
2. Encode the entropy as a 24-word English BIP-39 mnemonic. The optional BIP-39 passphrase is the empty string in v1. The mnemonic is a bearer recovery secret and MUST be displayed only during explicit identity creation/recovery; it MUST NOT be sent to a server or logged.
3. Convert the mnemonic to the 64-byte BIP-39 seed using the BIP-39 procedure.
4. Derive a 32-byte Ed25519 seed using HKDF-SHA-256 with the BIP-39 seed as input keying material, an empty salt, and the exact UTF-8 info bytes `acord/user-identity/v1`.
5. Apply Ed25519 as specified by RFC 8032 using that 32-byte seed as the secret-key input to derive the 32-byte public key. In-memory private-key representations are implementation details and are not protocol data.

The user's password, if used by a client, is only a local key-unlock or local encrypted-backup passphrase. It MUST NOT be used as input to steps 1–5, sent to a home server, or stored by the server. A client MUST protect the private key at rest using platform secure storage or an encrypted local vault. The transport/API document MUST specify any portable vault format before clients exchange such vault files.

The recovery mnemonic restores the same root key on another device. Users may copy/import that key to multiple devices; v1 treats all such devices as the same identity and cannot revoke one copy independently. If every private-key copy and the recovery mnemonic are lost, the identity is unrecoverable. Theft of any copy permits impersonation. Root-key replacement creates a new user ID in v1; preserving identity across root-key replacement requires a later succession protocol.

## 4. User ID derivation

Given the raw 32-byte Ed25519 root public key, compute:

```text
digest = SHA-256(ASCII("Acord user ID v1") || 0x00 || root_public_key)
user_id = "acord:usr1:" || BASE32-LOWER-NO-PADDING(digest)
```

`BASE32-LOWER-NO-PADDING` uses RFC 4648 Base32 alphabet `abcdefghijklmnopqrstuvwxyz234567`, omits `=` padding and whitespace, and produces exactly 52 characters for the 32-byte digest. The complete ID is `acord:usr1:` plus those 52 characters. Receivers MUST recompute and compare the ID exactly; uppercase, padding, alternate encodings and other prefixes are invalid.

The `user_id` is immutable for the lifetime of the root key. It is independent of username, display name, email, device, home server and network route. V1 MUST NOT use a username or home-server name as a user ID.

## 5. Home-server address and local account

The canonical machine handle is:

```text
<username>@<home_server_id>
```

For example, `alice@acord:srv1:<52-character-server-id>`. A UI MAY render this as “alice of Northstar” using the server's display label, but the label is not an authority or routing identity. The canonical handle changes when the username or home server changes; the `user_id` does not. Resolving and migrating a handle between servers is outside v1 and belongs to the later discovery/location protocol.

A home server stores:

- `user_id` (immutable primary identity key).
- `root_public_key` (32 bytes; unique and consistent with `user_id`).
- `home_server_id` (the server's own `server_id`; assigned by the server, never accepted from the client as an authority claim).
- `username` (required; unique within this home server).
- `display_name` (optional).
- `bio` (optional plain text).
- `avatar_ref` (optional server-local opaque reference; its media transfer binding is defined separately).
- `registered_at` and `profile_updated_at` (UTC Unix seconds, unsigned integer in protocol representations).
- `account_status` (`active` or `disabled`).

V1 username syntax is 3–32 ASCII characters matching `[a-z0-9_]{3,32}`. Uppercase is rejected rather than silently normalized. Uniqueness is scoped to one home server. A rename changes only the local account/handle, never the `user_id` or root key.

`display_name`, when present, MUST be valid UTF-8, 1–128 bytes, and contain no control characters. `bio`, when present, MUST be valid UTF-8 and at most 1,024 bytes; line feed and tab are allowed, other control characters are rejected. Clients render profile text as text and MUST NOT interpret it as HTML or script.

The initial avatar profile field is optional. Its upload/API binding MUST accept only static PNG or JPEG images, at most 1 MiB before decoding, with each dimension at most 4,096 pixels and at most 16 million pixels total. SVG and animated images are rejected. Servers MUST decode and re-encode accepted images to remove embedded metadata before serving them; the normalized output MUST also be at most 1 MiB or the upload is rejected. The canonical server-local `avatar_ref` and exact upload request are defined by the client/server API specification before that boundary is implemented.

V1 does not include email. Servers MUST NOT require or collect email as an identity, login or recovery field. V1 has no server-side account password. A local key-unlock passphrase is private client state and MUST NOT appear in registration, login, profile or diagnostic messages.

Before a client sends registration or login material, it MUST receive and verify the server's signed challenge in Section 7. The transport binding MUST provide confidentiality and integrity (for example, HTTPS/TLS or an equivalent authenticated encrypted channel). The server signature lets the client verify the claimed Acord `server_id`; it does not encrypt the connection.

## 6. Registration policy and state

Each server has a local registration mode:

- `open`: a valid unregistered identity may register if the requested username is available. This is the default for local development.
- `closed`: new registrations are rejected; existing accounts may authenticate.

Invite codes and operator approval queues are not part of v1. Changing the mode is an operator action and does not alter existing identities.

The transport-independent core exposes these operations with these semantics:

| Operation | Input | Result |
|---|---|---|
| `BeginRegistration` | `RegistrationIntent` | Signed `UserChallenge` for purpose `register` |
| `CompleteRegistration` | 16-byte challenge ID and 64-byte user signature | Persisted `RegisteredAccount` or a defined error |
| `BeginLogin` | 32-byte root public key | Signed `UserChallenge` for purpose `login`; issue the same shape for registered and unknown users |
| `CompleteLogin` | 16-byte challenge ID and 64-byte user signature | `AuthenticatedPrincipal` or generic `authentication_failed` |
| `GetProfile` | `user_id` | Public profile fields from Section 5, if found |
| `UpdateProfile` | Authenticated principal and profile changes | Updated local profile, atomically, or a defined error |

`RegistrationIntent` consists of `root_public_key` (32 bytes), `username` (string), optional `display_name`, optional `bio`, and optional `avatar_digest` (32-byte SHA-256 of the uploaded image bytes). The server derives `user_id` and `home_server_id`; clients MUST NOT supply authoritative values for them. A `UserChallenge` contains all fields listed in Section 7, including the root public key and server signature. `RegisteredAccount` and `AuthenticatedPrincipal` contain `user_id` and `home_server_id`; the registered-account result also returns the current public profile and `registered_at`.

The API/transport binding defines concrete request envelopes, routes, session representation, logout and avatar-byte transfer. It MUST preserve these operation semantics and all signed bytes. Milestone 2 may implement the identity and registration core behind an application interface; no remote client API may be exposed until its transport binding is specified.

Registration proceeds as follows:

1. The client creates/restores its key locally and derives `user_id`.
2. The client submits the public key and requested local profile to `BeginRegistration`.
3. The server validates registration policy and profile syntax, creates a challenge bound to the exact submitted key and profile, and returns it.
4. The client verifies the challenge's `server_id`, `user_id`, purpose and expiry, then signs the registration proof payload containing its exact registration intent in Section 7.
5. The client submits the challenge ID and signature to `CompleteRegistration`.
6. The server recomputes the identity, verifies the proof, checks challenge freshness/unused status and username uniqueness, then atomically persists the user and local account. It consumes the challenge before reporting success.

The username is not reserved when a challenge is issued. Two concurrent registrations may receive challenges for the same available name; at most one completion succeeds. When a completion operation receives a known, unexpired challenge ID, the server MUST atomically consume that challenge before checking purpose or signature; exactly one concurrent completion may proceed, and an invalid proof also consumes the challenge. This limits proof guessing and replay. A consumed challenge cannot be retried; the client obtains a fresh challenge. If the client loses the success response, it authenticates with a new login challenge; registration retry MUST NOT create a duplicate account.

## 7. Proof of control and authentication

The server generates each challenge with:

- `challenge_id`: 16 fresh random bytes.
- `nonce`: 32 fresh random bytes.
- `server_id`: the server's exact canonical Acord server ID.
- `user_id`: derived from the supplied public key.
- `purpose`: exactly `register` or `login`.
- `issued_at`: current UTC Unix second.
- `expires_at`: `issued_at + 120` seconds.
- `server_root_public_key`: the server's 32-byte Acord root public key.
- `server_signature`: an Ed25519 signature by that root key over the server-challenge payload below.

Challenges are single-use and MUST expire after 120 seconds. A server MUST reject a challenge with the wrong purpose, server ID, user ID, public key, username/profile intent, an already-consumed challenge, or `now >= expires_at`. Challenge state MUST be bounded and MUST be discarded on process restart; restart therefore invalidates all outstanding challenges.

Clients MUST reject a challenge if `issued_at` is more than 300 seconds in the future, `expires_at <= current_time`, or `expires_at - issued_at != 120`. The client MUST verify the server public key, server ID and challenge signature before it signs a user proof. Implementations use Unix seconds and must account for the stated 300-second clock-skew allowance.

The server challenge payload is the exact 8-element deterministic CBOR array:

```text
[1, server_id, user_id, purpose, challenge_id, nonce, issued_at, expires_at]
```

The server signature is Ed25519 over:

```text
ASCII("Acord Server UserChallenge v1") || 0x00 || server_challenge_payload_cbor
```

The client MUST derive `server_id` from `server_root_public_key` using the server-ID algorithm in the peer handshake protocol and verify `server_signature` before signing a user proof. This authenticates possession of the Acord server root key, not operator reputation or authorization.

For registration, the exact 12-element deterministic CBOR proof payload is:

```text
[1, server_id, "register", user_id, username, display_name, bio,
   avatar_digest, challenge_id, nonce, issued_at, expires_at]
```

`display_name`, `bio` and `avatar_digest` use CBOR `null` when absent. `avatar_digest`, when present, is the 32-byte SHA-256 digest of the exact image bytes submitted with the registration intent. Profile values in the completion request MUST exactly match the values bound to the challenge; clients MUST display/confirm the server ID and username before signing.

For login, the exact 8-element deterministic CBOR proof payload is:

```text
[1, server_id, "login", user_id, challenge_id, nonce, issued_at, expires_at]
```

For either purpose, the signature is Ed25519 over:

```text
ASCII("Acord UserProof v1") || 0x00 || proof_payload_cbor
```

The server MUST verify the signature using the supplied/stored public key and recompute `user_id`. Invalid registration proofs return `proof_invalid`; invalid, unknown-user and disabled-account login completions return the same `authentication_failed` result. A successful registration creates the account; a successful login establishes an authenticated principal for that account. The transport binding defines how that principal is represented as a session and how logout/revocation work. It MUST NOT introduce a password stored by the server.

For login, the server SHOULD return the same challenge shape for a syntactically valid public key whether or not its derived user ID is registered. Completion failures for unknown users and invalid signatures SHOULD use the same externally visible authentication error to reduce account enumeration.

## 8. Profile updates

An authenticated user may change `username`, `display_name`, `bio` and avatar without changing `user_id`. The server validates the same syntax/limits as registration and applies the update atomically. A username conflict leaves the existing profile unchanged. Only the home server may mutate its local account profile. Email and password fields are invalid and MUST be rejected if supplied.

Profile lookup returns the immutable `user_id`, current `home_server_id`, current username/handle, optional display name, bio and avatar reference, registration timestamp and account status. It never returns private key material, password/passphrase material, login challenge state or bearer session secrets.

## 9. Errors and limits

The transport binding maps these semantic outcomes to its own versioned error representation:

| Outcome | Meaning | Retry guidance |
|---|---|---|
| `malformed_request` | Invalid key length, ID syntax, encoding or profile field | Do not retry unchanged input |
| `registration_closed` | Server does not accept new accounts | Retry only after operator policy changes |
| `username_unavailable` | Username is already in use or disallowed by local policy | Choose another username |
| `already_registered` | User ID already has a local account | Authenticate instead |
| `challenge_expired` | Challenge expired or was consumed | Request a fresh challenge |
| `proof_invalid` | Signature, key, ID, purpose or bound intent does not match | Do not retry unchanged proof |
| `authentication_failed` | Login proof invalid or account unknown/disabled | Do not reveal which condition failed |
| `resource_limit` | Server cannot allocate a challenge or process the request | Retry with bounded backoff |
| `internal_error` | Unexpected server failure | Do not expose secrets or internal details |

Implementations MUST cap registration/profile metadata at 16 KiB excluding the separately transferred avatar body. Avatar upload MUST be capped at the limits in Section 5 before decoding; implementations MUST check dimensions and pixel count before allocating the decoded bitmap. Registration and login challenge state MUST have a finite per-server cap. Authentication and registration endpoints MUST be rate-limited; exact transport/source-route thresholds belong to the deployment profile and MUST NOT be represented as proof of identity.

## 10. Privacy and security

- The user private key and recovery mnemonic never leave the client.
- Server authentication proves control of an identity key; it does not prove a legal name, unique human, trustworthiness or ownership of an email address.
- `user_id`, username and home server are public identifiers when disclosed. A handle is mutable and can be reassigned after rename according to server policy; it is not proof of identity.
- The server MUST protect stored public account data and session/challenge state according to the storage profile, avoid logging authentication proofs or bearer secrets, and never log private keys or recovery words.
- The protocol does not provide end-to-end encryption for messages.
- A compromised device holding the root key can impersonate the user. V1 has no per-device revocation or root-key succession.

## 11. Version compatibility

The identity derivation, user-ID syntax, proof payload arrays, signature domain and field meanings are fixed in v1. A breaking change requires a new protocol version and an explicit migration plan. Unknown profile fields MUST NOT be silently interpreted as v1 fields. The client/server transport binding may evolve independently only if it preserves these v1 identity and proof semantics.

## 12. References

- [BIP-39 mnemonic code](https://github.com/bitcoin/bips/blob/master/bip-0039.mediawiki)
- [RFC 5869 — HKDF](https://www.rfc-editor.org/rfc/rfc5869.html)
- [RFC 8032 — EdDSA/Ed25519](https://www.rfc-editor.org/rfc/rfc8032.html)
- [RFC 8949 — CBOR deterministic encoding](https://www.rfc-editor.org/rfc/rfc8949.html#section-4.2)

## 13. Conformance vectors

[`test-vectors/user-identity-v1.json`](test-vectors/user-identity-v1.json) contains a deterministic public test identity, derived user ID, registration/login proof payload bytes and Ed25519 signatures. Its all-zero entropy and key material are public test data and MUST NOT be used for real accounts.

An implementation claiming core v1 conformance MUST reproduce the identity derivation and signatures and test valid registration/login proof, wrong public key/ID, invalid signature, modified username/profile intent, wrong server/purpose, expired challenge, replayed challenge, duplicate user, duplicate local username, registration-closed policy and profile validation limits.
