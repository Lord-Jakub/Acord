# Acord Server Identity and Peer Handshake Protocol

- **Protocol:** Acord authenticated server handshake
- **Version:** 1
- **Status:** Accepted specification; Go implementation and two-node test available
- **Date:** 2026-12-07
- **Normative scope:** Server identity derivation, transport-peer binding, and one bounded handshake over an authenticated bidirectional byte stream
- **Out of scope:** User identity, user authentication, community authorization, federation events, discovery, relays, NAT traversal, anonymity and end-to-end encryption

This document defines observable behavior independently of programming language and library. Any implementation that follows these rules can interoperate with another conforming implementation over a transport profile that supplies an authenticated remote transport identity and a reliable bidirectional byte stream.

The protocol uses the requirements words **MUST**, **MUST NOT**, **REQUIRED**, **SHOULD**, **SHOULD NOT**, and **MAY** in their RFC 2119 sense.

## 1. Design and trust model

An Acord server has a stable application identity derived from an Ed25519 root public key. A transport (initially Go libp2p) has its own peer identity. A signed binding associates one server identity with one transport identity. The identifiers MUST remain distinct.

The handshake authenticates the server identity and proves that a live stream can exchange messages. It does not imply trustworthiness, authorization, a human operator's identity, or permission to access data. Implementations MUST authorize every later operation under that operation's protocol and local policy.

The default policy is open handshake admission: any reachable peer MAY attempt the bounded handshake unless a local denylist or allowlist policy rejects it. A successfully identified peer receives no privileges by virtue of this handshake. “Normal-looking” names, addresses and self-descriptions are not security signals.

## 2. Terms and byte conventions

- **Root key:** The long-term Acord server Ed25519 key pair.
- **Transport identity:** The identity authenticated by the transport for this live connection.
- **Binding:** A root-key signature associating a server ID and public key with one transport identity.
- **Frame:** A four-byte length followed by one deterministic-CBOR item.
- **Unix time:** Unsigned seconds since 1970-01-01T00:00:00Z, ignoring leap seconds.
- **ASCII string:** Exact US-ASCII bytes, no implicit terminator unless `\0` is shown.
- **CBOR:** RFC 8949 core deterministic encoding, definite lengths only. Protocol arrays have the exact field count shown. Maps, tags, floats, indefinite-length items, duplicate semantic values, and trailing data are forbidden.

Integers are unsigned unless a field explicitly says otherwise. Byte strings are raw bytes, not base64 or multibase text. Text fields are UTF-8 and MUST satisfy the narrower grammar specified for that field.

## 3. Server identity and recovery

### 3.1 Root key creation and recovery

1. Generate exactly 32 bytes of entropy using a cryptographically secure random-number generator.
2. Encode those bytes as a 24-word English BIP-39 mnemonic. Implementations MUST use the English word list and standard BIP-39 checksum. The operator does not choose the words.
3. For identity recovery, validate exactly 24 lowercase English words and canonicalize them as those words joined by one ASCII space, with no leading or trailing whitespace. Convert that canonical mnemonic to the standard 64-byte BIP-39 seed using the BIP-39 PBKDF2-HMAC-SHA512 procedure and an empty optional passphrase.
4. Derive a 32-byte Ed25519 seed using HKDF-SHA-256 (RFC 5869), with the BIP-39 seed as input key material, empty salt, and the exact ASCII `info` bytes `acord/server-identity/v1`.
5. Generate the Ed25519 key pair from that 32-byte seed as defined by RFC 8032.

The optional BIP-39 passphrase MUST be empty. A user-entered passphrase MUST NOT be used as identity entropy. The root key is stored in the encrypted local keystore defined by [`server-keystore-v1.md`](../architecture/server-keystore-v1.md); keystore encryption MUST NOT affect identity derivation.

The mnemonic is a bearer secret. An implementation MUST show it only during explicit identity initialization or recovery, MUST NOT log or transmit it, and SHOULD require an operator confirmation that the backup was recorded. A lost machine key can be restored from the mnemonic. If both the machine key and mnemonic are lost, the identity is unrecoverable. Theft of the mnemonic permits impersonation.

The root private key MUST be stored with restrictive local permissions or in a suitable secret provider. It MUST NOT be placed in source control, ordinary logs, protocol messages, or unencrypted backups. Key encryption and unattended startup behavior are outside this wire protocol and must be specified by the implementation's keystore contract.

### 3.2 Server ID

The root public key is exactly 32 raw Ed25519 bytes. Compute:

```text
digest = SHA-256(ASCII("Acord server ID v1") || 0x00 || root_public_key)
server_id = "acord:srv1:" || BASE32-LOWER-NO-PADDING(digest)
```

`BASE32-LOWER-NO-PADDING` is RFC 4648 Base32 using alphabet `abcdefghijklmnopqrstuvwxyz234567`, with `=` padding omitted and no whitespace. The encoded digest is 52 characters. The complete ID is `acord:srv1:` followed by those 52 characters. A receiver MUST recompute and compare the ID exactly; uppercase, padding, alternate encodings, and other prefixes are invalid.

The ID is self-certifying and needs no central allocator. Finite IDs cannot provide mathematical uniqueness without coordination. A 256-bit digest makes accidental collision probability negligible; a collision would require a cryptographic break or an infeasible search. Names and DNS aliases are not identities.

### 3.3 Transport identity binding

Each running server has a transport identity key managed by its transport adapter. It MUST be distinct from the Acord root key. V1's `libp2p` profile uses an independent Ed25519 host key derived from a second, independently generated 32-byte seed stored in the encrypted server keystore. The authenticated transport identity is the raw binary libp2p Peer ID obtained from the established secure connection. A network endpoint change does not change this Peer ID; replacing the host key does.

The root key signs a binding payload encoded as the following eight-element CBOR array:

```text
[1, server_id, root_public_key, transport_id, transport_peer_id,
   sequence, issued_at, expires_at]
```

The array has eight elements in this exact order:

| Index | Type | Meaning |
|---:|---|---|
| 0 | unsigned integer, value `1` | Binding format version |
| 1 | text string | Exact `server_id` |
| 2 | byte string, 32 bytes | Root Ed25519 public key |
| 3 | text string | Transport profile identifier; `libp2p` for the initial profile |
| 4 | byte string | Canonical binary transport identity; raw libp2p Peer ID bytes for `libp2p` |
| 5 | unsigned integer, at least `1` | Binding sequence; equal to `issued_at` Unix seconds |
| 6 | unsigned integer | Issued-at Unix time |
| 7 | unsigned integer | Expiration Unix time |

The signature is the 64-byte Ed25519 signature over:

```text
ASCII("Acord ServerPeerBinding v1") || 0x00 || binding_payload_cbor
```

`binding_payload_cbor` MUST use RFC 8949 core deterministic encoding exactly. No signature field is part of the signed payload. The `server_id` MUST match the root public key. V1 registers only the `libp2p` transport profile. An unknown transport profile MUST be rejected with error `5`.

In v1, `sequence` is the Unix-second value of `issued_at`; the two fields MUST be equal. An issuer MUST use its current Unix second and MUST NOT issue a second binding for the same `(server_id, transport_id)` in the same second. It MUST persist the highest local binding sequence/floor in its encrypted keystore and wait until the wall clock advances beyond that value before issuing another binding. On identity restore, the new host key's sequence floor is set to the current Unix second, preventing immediate reuse of a sequence from a recently lost host key. If a remote has observed a greater sequence, the restored server must correct its clock and wait until its current time exceeds that sequence before it can bind successfully.

Bindings are valid for no more than 90 days. `expires_at` MUST be greater than `issued_at` and no greater than `issued_at + 7,776,000` seconds. A verifier MUST reject a binding if `issued_at` is more than 300 seconds in the future or if `expires_at` is not later than the verifier's current time. Implementations SHOULD renew the binding when 30 days or less remain. A changed transport identity MUST use a greater sequence.

For each previously seen `(server_id, transport_id)`, an implementation MUST persist the greatest accepted sequence and SHA-256 digest of the binding payload. It MUST reject a lower sequence and MUST reject a different payload with an equal sequence. It MAY accept an identical payload with an equal sequence. On first contact there is no prior sequence to compare, so validity is bounded by the signed expiry. Updating the high-water mark MUST be atomic and durable before reporting handshake success.

If the machine or transport key is lost, the owner restores the root key from the mnemonic, creates a new transport identity, and signs a new binding using a Unix second greater than its restore-time sequence floor. This preserves `server_id` while changing the transport identity. Root-key compromise requires retiring the server ID; v1 has no root-key succession mechanism.

## 4. Transport-independent handshake protocol

The protocol requires a reliable, bidirectional byte stream with an authenticated remote transport identity. A transport binding MUST define how its native peer identity maps to `(transport_id, transport_peer_id)` and MUST provide stream reset/close behavior. The application protocol does not depend on Go types or libp2p APIs.

For libp2p, the protocol identifier is `/acord/peer/handshake/1.0.0`. The libp2p adapter maps the authenticated remote Peer ID to `transport_id = "libp2p"` and its raw binary Peer ID bytes. It MUST NOT trust a Peer ID supplied only inside a message.

### 4.1 Framing

Each frame is:

```text
uint32_be payload_length || payload
```

`payload_length` is a four-byte unsigned big-endian byte count for the following single CBOR item. Valid lengths are 1 through 16,384 inclusive. Each side MUST read exactly the announced number of bytes, reject truncated frames, reject larger or zero lengths, decode exactly one CBOR item, and reject trailing bytes or non-deterministic encodings. The frame length excludes the four-byte prefix.

### 4.2 Messages

Every message is a CBOR array with exact arity and field order. Message type is the first element.

**PeerHello** — `[1, server_id, root_public_key, binding_payload, binding_signature, capabilities]`

| Position | Type | Rule |
|---:|---|---|
| 0 | unsigned integer `1` | Message type |
| 1 | text string | Canonical Acord server ID |
| 2 | byte string, 32 bytes | Root public key |
| 3 | byte string | Complete encoded binding payload array; maximum 4,096 bytes |
| 4 | byte string, 64 bytes | Binding signature |
| 5 | array of text strings | Capabilities, sorted in ascending ASCII byte order, unique |

V1 requires the capability `probe/1`. It grants only the probe behavior below. Unknown capability names MUST be ignored, except that a missing required `probe/1` MUST reject the handshake. Future capabilities require their own specification. Capability names are 1–64 lowercase ASCII characters from `[a-z0-9._/-]`.

`root_public_key`, `server_id`, the corresponding fields in `binding_payload`, and the authenticated transport identity MUST all agree. The signature MUST verify. The binding MUST pass time and sequence validation in Section 3.3.

**ProbeRequest** — `[2, nonce]`, where `nonce` is a 32-byte cryptographically random value.

**ProbeResponse** — `[3, nonce]`, where `nonce` is an exact byte-for-byte echo of the request received from the other endpoint.

**Reject** — `[4, error_code]`, where `error_code` is one of the values in Section 6. A receiver MAY close/reset the stream without a Reject if it cannot safely decode a frame or if the stream deadline has expired.

### 4.3 State machine

Both endpoints run the same state machine independently:

1. **Open:** Negotiate the exact versioned transport protocol and open a stream. Failure to negotiate is an unsupported-protocol failure.
2. **Hello exchange:** Each endpoint writes one `PeerHello`, then reads one message. A `Reject` terminates the handshake. Any other message type or invalid `PeerHello` terminates it with the corresponding error.
3. **Probe exchange:** Each endpoint generates a cryptographically random 32-byte nonce and writes one `ProbeRequest`. Each endpoint then reads the other endpoint's `ProbeRequest`, writes one `ProbeResponse` echoing the nonce in that received request, and reads one `ProbeResponse` echoing its own nonce. A `Reject`, wrong message type, or wrong nonce terminates the handshake. Both requests MUST be written before either endpoint reads, so the exchange works symmetrically without assigning initiator/responder roles.
4. **Commit binding state:** Atomically compare and durably record the accepted binding sequence and SHA-256 digest of the binding payload for the remote `(server_id, transport_id)`. Reject rollback or equal-sequence equivocation.
5. **Established:** Report the remote `server_id`, transport identity, selected protocol version, and common known capabilities to the caller. The stream may then be closed; v1 defines no application data exchange after the probe.

Both endpoints MUST complete all validation before reporting success. A success at one endpoint does not imply the other endpoint succeeded if the connection fails during finalization.

### 4.4 Versioning and compatibility

The transport protocol identifier includes major and minor versions. V1 implementations MUST offer `/acord/peer/handshake/1.0.0`. A peer that cannot negotiate that exact identifier is unsupported; implementations MUST NOT silently interpret a different version as v1. A breaking field, signature, state-machine or error-semantics change requires a new protocol identifier/version and an explicit compatibility plan.

Unknown capability names are forward-compatible hints and do not change v1 behavior. V1 message arrays have fixed arity; unknown fields are not permitted. A future version can define extensions without changing v1 interpretation.

## 5. Default policy and resource limits

- Unless configured otherwise, any reachable peer may attempt the identity handshake.
- An operator-configured denylist rejects the matching `server_id` with error `4`.
- If an allowlist is configured, only listed `server_id` values may complete the handshake; other peers receive error `4`.
- A configured expected transport identity MAY additionally pin the transport peer identity for a server ID. A mismatch is error `2`.
- Successful identity verification does not authorize user, community, federation-event or inbox operations.
- The complete handshake deadline is 10 seconds from opening the stream. Expiry resets/closes the stream; it need not send a Reject.
- An implementation MUST limit concurrent handshake streams to at most 32 per process in the default profile. A busy server rejects excess streams with error `6` where possible.
- Maximum frame and binding payload sizes are specified in Section 4.1 and 4.2. Implementations MUST reject values above the limits before unbounded allocation.
- Implementations MUST apply transport connection/resource limits and SHOULD rate-limit repeated failures per transport identity and source route. Rate limits MUST NOT be interpreted as identity proof.

## 6. Errors

Reject codes have the following meanings. Error descriptions are local diagnostics; wire Reject carries only the numeric code.

| Code | Meaning | Retry guidance |
|---:|---|---|
| 1 | Malformed frame or message | Do not retry unchanged input |
| 2 | Invalid server ID, signature, transport binding, or pinned transport identity mismatch | Do not retry without corrected identity/configuration |
| 3 | Expired/future binding, sequence rollback, or equal-sequence equivocation | Do not retry the same binding |
| 4 | Rejected by local allowlist/denylist policy | Permanent until local policy changes |
| 5 | Transport profile or required capability unsupported | Do not retry v1 unchanged |
| 6 | Resource/concurrency limit reached | Retry with bounded backoff before expiry |
| 7 | Internal failure | Retry only with bounded backoff |

Transport protocol negotiation failure, stream reset, timeout, and disconnect may occur before a Reject can be sent. Implementations MUST expose these as distinct local error categories even though no protocol error frame is transmitted.

## 7. Security and privacy considerations

- The recovery mnemonic and root private key are secrets. The mnemonic MUST never cross the network.
- The libp2p secure connection authenticates the transport identity; the signed binding associates it with the Acord root identity. Neither proves operator reputation.
- Open handshake admission permits resource-exhaustion attempts. The size, concurrency, timeout and transport limits above are mandatory baseline controls, not a complete abuse-prevention system.
- A 90-day binding expiry bounds acceptance of an old signed binding for a party with no newer sequence state. Once a newer sequence is durably observed, lower sequences are rejected.
- The root key is online for v1 signing. Compromise allows server impersonation and requires retiring that server ID; secure hardware signing and root succession are future work.
- Transport confidentiality is not end-to-end encryption of Acord messages. The handshake exchanges public identity material and capabilities only.
- The protocol does not conceal server IDs or transport peer identities from the connected peer.

## 8. Identity derivation test vector

This vector is public test data only; it is not a usable server secret. It uses 32 bytes of zero entropy.

```text
entropy:
  0000000000000000000000000000000000000000000000000000000000000000

BIP-39 English mnemonic (24 words):
  abandon abandon abandon abandon abandon abandon abandon
  abandon abandon abandon abandon abandon abandon abandon abandon
  abandon abandon abandon abandon abandon abandon abandon abandon
  art

BIP-39 seed (empty optional passphrase):
  408b285c123836004f4b8842c89324c1f01382450c0d439af345ba7fc49acf70
  5489c6fc77dbd4e3dc1dd8cc6bc9f043db8ada1e243c4a0eafb290d399480840

HKDF-SHA-256 Ed25519 seed:
  664430e745edd4ce0d3b37a8d255a60c1e21e23f4ff84f89a5f758d992f655ac

Ed25519 public key:
  d3a04e8ebd434313b60f8957e3c97242bba82a9e945a5a18382fff7cabee979d

server_id:
  acord:srv1:7ksk6wohb5b34x64z6i7ppqdhtbynnzvjof5d7u5vs55oczyxlza
```

## 9. Conformance requirements

An independent implementation MUST be able to reproduce the following fixtures and outcomes before claiming v1 conformance:

- BIP-39 entropy-to-mnemonic, mnemonic-to-seed, HKDF output, Ed25519 public key and signature fixtures.
- Server ID derivation fixture, including exact lowercase base32 text.
- Binding CBOR bytes and Ed25519 signature fixture.
- Valid two-peer exchange over an authenticated local stream.
- Wrong root key/ID, invalid signature, transport identity mismatch, expired/future binding, overlong binding, rollback, equal-sequence equivocation, and valid higher sequence.
- Missing required capability, unknown optional capability, malformed/non-deterministic CBOR, wrong arity/type, truncated frame, zero/oversize frame, and trailing bytes.
- Probe nonce mismatch, Reject handling, timeout, disconnect, concurrency limit, allowlist and denylist behavior.
- Recovery of the same server ID and creation of a new transport identity/binding after loss of the machine key.

The implementation must publish concrete binding and handshake byte fixtures alongside its tests. The identity derivation vector above is mandatory. [`test-vectors/server-identity-handshake-v1.json`](test-vectors/server-identity-handshake-v1.json) provides a complete deterministic identity, binding, hello-frame and probe fixture. The Markdown protocol remains canonical; test fixtures may be shared as language-neutral JSON/CBOR byte files.

The symmetric probe sequence above resolves the previous ambiguous ordering: both endpoints send requests first, both answer the request received from the other endpoint, and both verify the response to their own request. This preserves the defined message fields while making the exchange implementable without initiator/responder roles.

## 10. References

- [BIP-39 mnemonic code](https://github.com/bitcoin/bips/blob/master/bip-0039.mediawiki)
- [RFC 5869 — HKDF](https://www.rfc-editor.org/rfc/rfc5869.html)
- [RFC 8032 — EdDSA/Ed25519](https://www.rfc-editor.org/rfc/rfc8032.html)
- [RFC 8949 — CBOR, deterministic encoding](https://www.rfc-editor.org/rfc/rfc8949.html#section-4.2)
- [libp2p Peer IDs](https://github.com/libp2p/specs/blob/master/peer-ids/peer-ids.md)
- [libp2p TLS security and peer authentication](https://github.com/libp2p/specs/blob/master/tls/tls.md)
