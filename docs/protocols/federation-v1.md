# Acord Federation v1

- **Status:** Proposed Milestone 4 contract; requires review before implementation
- **Version:** 1 (`/acord/federation/1.0.0`)
- **Participants:** Independently operated Acord servers
- **Related:** [server identity and handshake v1](server-identity-and-handshake-v1.md), [server descriptor v1](server-descriptor-v1.md), [cross-server membership v1](cross-server-membership-v1.md), [user identity v1](user-identity-v1.md)

## 1. Scope and authority

Federation v1 is a bounded server-to-server request/response protocol over a libp2p TCP connection. It authenticates the remote Acord server using the existing peer handshake before federation operations. The community server remains authoritative for community membership, roles, channels and messages. A user's home server remains authoritative for its local account and profile. Federation does not make either server globally trusted.

V1 supports signed server descriptor retrieval and public home-profile lookup, including normalized avatar bytes. It does not replicate community message history, provide store-and-forward queues, create home-server accounts, migrate identities, carry direct messages, or implement a DHT. Community clients connect directly to the community server. Durable federation delivery and broad retry guarantees remain Milestone 5 work.

## 2. Transport and session state

The transport MUST provide an authenticated libp2p TCP stream. Before opening a federation stream, both servers MUST complete `/acord/peer/handshake/1.0.0` on the same live peer connection and verify the peer binding against the authenticated transport Peer ID. The federation handler MUST compare the handshake result's `server_id` with the connection's cached authenticated peer; it MUST NOT accept a caller-supplied server ID as authentication.

The exact stream protocol identifier is `/acord/federation/1.0.0`. No version fallback or silent reinterpretation is allowed. V1 messages use RFC 8949 core deterministic CBOR. Each frame has a four-byte unsigned big-endian payload length followed by exactly that many CBOR bytes. Payload length MUST be 1–2,097,152 bytes. Indefinite-length CBOR, tags, non-deterministic encodings, unknown message fields and trailing bytes are rejected.

An implementation MUST set a 10-second deadline for each request/response exchange, allow at most one outstanding request per stream, and cap active federation streams at 32 per process and 8 per remote server. It MUST close streams on timeout, malformed frames, connection identity change or a response whose request ID does not match.

## 3. Messages

Every top-level message is a fixed-arity CBOR array. `request_id` is exactly 16 cryptographically random bytes and is unique among requests from a server for at least 24 hours.

```text
Request  = [1, request_id, operation, payload]
Response = [2, request_id, payload]
Error    = [3, request_id, error_code, retry_after_ms]
```

`operation` is an ASCII string. `retry_after_ms` is an unsigned integer or CBOR null. A receiver MUST return the same `request_id` in its one response. Read-only operations are safe to retry with a new request ID after a timeout; there are no mutation operations in federation v1.

### 3.1 `descriptor.get`

Request payload is CBOR null. Response payload is `[descriptor_payload_bytes, descriptor_signature_bytes]` as defined in [server descriptor v1](server-descriptor-v1.md). The response MUST describe the authenticated responding server. A server unable to produce a currently valid descriptor returns error `unavailable`.

### 3.2 `user.profile.get`

Request payload is exactly `[user_id, nonce]`, where `user_id` is a canonical `acord:usr1:` identifier and `nonce` is 32 fresh random bytes. The responding server MUST return data only for an active account whose local home server is itself. Unknown or disabled accounts return the same error `not_found`.

Response payload is exactly:

```text
[profile_payload_bytes, profile_signature_bytes, avatar_bytes]
```

`profile_payload_bytes` encodes this exact deterministic-CBOR array:

```text
[1, home_server_id, home_root_public_key, user_id, user_root_public_key,
  username, display_name, bio, registered_at_ms, profile_updated_at_ms,
  account_status, avatar_ref, avatar_media_type, avatar_sha256, nonce,
  issued_at, expires_at]
```

Fields use:

- `home_server_id`: the responder's canonical Acord server ID.
- `home_root_public_key`: 32-byte server Ed25519 root public key; MUST derive `home_server_id`.
- `user_root_public_key`: 32-byte user Ed25519 public key; MUST derive `user_id` per user identity v1.
- `display_name`, `bio`, `avatar_ref`, `avatar_media_type`, and `avatar_sha256`: explicit CBOR null when absent.
- `registered_at_ms` and `profile_updated_at_ms`: unsigned Unix milliseconds with the semantics in user identity v1.
- `account_status`: exactly `active`.
- `avatar_media_type`: `image/png` or `image/jpeg` when an avatar exists.
- `avatar_sha256`: 32-byte SHA-256 digest of normalized avatar bytes, or null when absent.
- `nonce`: exact 32-byte request nonce.
- `issued_at` and `expires_at`: unsigned Unix seconds; issue time is current server time and expiry is at most 120 seconds later.

The home server signs the exact profile payload bytes with Ed25519 over:

```text
ASCII("Acord HomeProfile v1") || 0x00 || profile_payload_bytes
```

When `avatar_ref` is null, `avatar_bytes` is CBOR null. Otherwise it is a byte string of normalized PNG/JPEG bytes no larger than 1,048,576 bytes; its SHA-256 MUST equal `avatar_sha256`. The bytes MUST follow avatar API v1 normalization. The profile query response MUST NOT contain private keys, session tokens, challenge state, local passphrases, message data, private community data or records for disabled/unknown accounts.

The requester MUST verify the response signature, the home server ID and key against the authenticated peer and its accepted server descriptor, the user ID against `user_root_public_key`, the nonce against its outstanding request, `account_status`, timestamps/expiry, avatar digest and avatar media type before caching or displaying the profile. A response with a valid signature but wrong nonce MUST be rejected as replay.

## 4. Errors and retry behavior

Error codes are fixed:

| Code | Name | Meaning and retry rule |
|---:|---|---|
| 1 | `malformed` | Invalid encoding, arity, field type or ID; do not retry unchanged. |
| 2 | `unauthorized` | The stream is not authenticated by peer handshake v1; close the stream. |
| 3 | `unsupported_operation` | Operation is not defined by v1; do not retry on this stream. |
| 4 | `not_found` | User is unknown or disabled; do not disclose which. |
| 5 | `rate_limited` | Retry only after `retry_after_ms`; otherwise null. |
| 6 | `unavailable` | Temporary local service failure; retry with bounded backoff. |
| 7 | `internal` | Unexpected failure; do not expose internal details. |

An unknown code, malformed Error, mismatched request ID, unexpected message type or second response closes the stream. Local diagnostics MUST distinguish timeout, disconnect, peer identity failure, remote error and invalid signed payload.

V1 profile reads are idempotent and do not have durable acknowledgements or replay windows beyond the nonce and validity checks. A timeout is an unknown read outcome and may be retried with a new nonce. A requester SHOULD use exponential backoff from 250 ms to 30 seconds with jitter, at most five attempts per user-profile refresh. No retry may exceed local rate or route policy.

## 5. Resource limits

- Maximum frame: 2 MiB; maximum descriptor payload: 16 KiB; maximum profile metadata payload: 16 KiB; maximum normalized avatar: 1 MiB.
- Maximum concurrent profile lookups per remote server: 8; maximum requests per authenticated peer: 60/minute by default.
- Maximum decoded CBOR nesting depth: 8; arrays: 64 items; maps are not used in v1 wire messages.
- Implementations MUST reject oversized lengths before allocating, MUST close slow streams at the deadline, and MUST limit cached profile count/bytes according to local policy.
- Log request operation, remote `server_id`, error category and duration. Do not log profile bio, avatar bytes, signatures, nonces, private keys or message content.

## 6. Versioning and security

Unknown operations fail with `unsupported_operation`; implementations MUST NOT guess their semantics. A change to fixed arity, signature domain, profile authority, avatar normalization, identity check, error meaning or retry behavior requires a new major protocol identifier. A future additive operation requires a new protocol identifier or a separately negotiated capability; it MUST NOT be inferred from a higher unrelated version.

The secure transport and handshake authenticate the server-to-server connection. Profile signatures make a home-server claim independently verifiable. Neither establishes that the home server is honest. Community hosts decide whether to trust a home-server profile claim. Profile data is public account data and may be cached only as a community-local snapshot; the home server remains its source of truth. This protocol does not provide end-to-end encryption.

## 7. Conformance

Independent implementations MUST share fixtures for descriptor request/response, profile lookup with and without avatar, exact canonical bytes and valid signatures. Positive descriptor and no-avatar profile signatures are in [`milestone-4-v1.json`](test-vectors/milestone-4-v1.json); the reference validation time is Unix second `1700000001`. Negative cases MUST cover wrong response server/key, unknown/disabled account, wrong user-key/ID pair, nonce mismatch/replay, expired/future profile, bad signature, mismatched avatar digest/media type, oversized avatar/frame, unsupported operation, malformed CBOR, request-ID mismatch, timeout, duplicate request and rate limiting. Test keys and profiles MUST be explicitly marked as public test data.
