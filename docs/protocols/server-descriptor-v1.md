# Acord Server Descriptor v1

- **Status:** Normative Milestone 4 implementation contract; topology decision recorded in [ADR-007](../decisions/ADR-007-milestone-4-peer-mesh-and-profile-policy.md)
- **Version:** 1
- **Scope:** Signed server identity, current TCP/libp2p endpoints and protocol capabilities exchanged through a bounded peer-exchange mesh
- **Non-goals:** Public DHT, global directory, aliases, NAT traversal, relay discovery, user home-server migration
- **Related:** [server identity and handshake v1](server-identity-and-handshake-v1.md), [federation v1](federation-v1.md), [ADR-001](../decisions/ADR-001-go-and-libp2p.md)

## 1. Roles and authority

A server descriptor is a root-key-signed statement by one Acord server about its current network endpoints and protocol capabilities. The stable `server_id` is derived from the descriptor's Ed25519 root public key exactly as specified by server identity and handshake v1. A libp2p Peer ID is an endpoint transport identity; it MUST NOT be used as `server_id`.

The descriptor authenticates who made the statement. It does not certify operator reputation, endpoint safety, community policy or user claims. A receiver MUST validate the signature and sequence before caching or dialing endpoints. A descriptor received over an authenticated connection remains subject to signature, expiry and rollback checks. Peer exchange is discovery, not endorsement or authorization.

Milestone 4 obtains initial reachability from optional operator-configured seed peers, then learns descriptors through authenticated peer exchange. There is no central registry or globally trusted discovery provider. A descriptor MUST NOT cause a client or server to dial an endpoint forbidden by local transport policy.

## 2. Encoding and signature

All signed payloads use RFC 8949 core deterministic CBOR. The payload is exactly this 8-element array:

```text
[1, server_id, root_public_key, sequence, issued_at, expires_at,
   endpoints, capabilities]
```

Types and rules:

| Index | Field | Type and semantics |
|---:|---|---|
| 0 | version | Unsigned integer exactly `1`. |
| 1 | server_id | Canonical `acord:srv1:` identity string; MUST derive from `root_public_key`. |
| 2 | root_public_key | Byte string of exactly 32 Ed25519 public-key bytes. |
| 3 | sequence | Positive unsigned 64-bit integer, strictly increased for each changed descriptor signed by this root key. |
| 4 | issued_at | Unsigned Unix seconds in UTC. |
| 5 | expires_at | Unsigned Unix seconds in UTC; greater than `issued_at` and no more than 604,800 seconds later. |
| 6 | endpoints | Array of 1–16 distinct canonical libp2p multiaddresses, sorted by UTF-8 byte order. |
| 7 | capabilities | Array of 1–32 distinct protocol identifiers, sorted by UTF-8 byte order. |

Each endpoint MUST be a supported TCP multiaddress ending in `/p2p/<canonical-PeerID>`. V1 supports `/ip4`, `/ip6`, `/dns4` or `/dns6`, followed by `/tcp/<port>` and `/p2p/<PeerID>`. Port is 1–65535. A descriptor may contain loopback, private, link-local or unique-local routes for private deployments, but descriptor-based dialing MUST reject those destinations unless `network.allow_private_peer_routes` is true in config v4. Explicitly configured seed routes are operator-authorized for private addresses. Unspecified and multicast IP addresses MUST be rejected in all cases. For DNS, policy is checked against every concrete destination immediately before the socket is opened, and the transport MUST use the checked address for that dial. V1 does not advertise an HTTP API origin; clients obtain that origin from an operator-configured value or a later descriptor version.

Capability identifiers are 1–64 lowercase ASCII characters matching `[a-z0-9._/-]+`. `acord/federation/1` identifies federation v1. Unknown capabilities are retained as opaque values and MUST NOT be treated as support for a different protocol.

The descriptor signature is exactly 64 Ed25519 bytes over:

```text
ASCII("Acord ServerDescriptor v1") || 0x00 || descriptor_payload_cbor
```

The signature is transmitted separately from the payload. JSON bindings, where used for diagnostics, represent byte strings as unpadded base64url and MUST carry the exact CBOR payload bytes used for signature verification.

## 3. Freshness, state and validation

An implementation MUST reject a descriptor when any of these conditions holds:

- CBOR is not deterministic, has trailing bytes, uses the wrong arity/type, or exceeds 16 KiB.
- The root key does not derive the stated `server_id`, the signature is invalid, an endpoint is malformed, or a list is unsorted/duplicated.
- `issued_at` is more than 300 seconds in the future, `expires_at <= now`, or validity exceeds seven days.
- A higher sequence is already stored for the `server_id` and the incoming sequence is lower.
- The sequence equals the stored sequence but the SHA-256 digest of payload differs (equivocation).

The receiver MUST atomically persist the accepted `(server_id, sequence, SHA-256(payload), expires_at)` high-water mark before using an endpoint. Equal sequence and equal digest is an idempotent duplicate. A higher valid sequence replaces the current cached descriptor. Expiry makes endpoints ineligible for new dials but MUST NOT erase the sequence high-water mark. A receiver MUST NOT restore a descriptor from an older sequence after cache expiry or process restart.

The sender SHOULD renew a descriptor before expiry and MUST increase `sequence` whenever any signed field changes. Sequence gaps are allowed. The receiver MUST NOT infer ordering from wall-clock timestamps.

## 4. Exchange and bootstrap behavior

The initial address for a connection comes from `network.bootstrap_peers`, a user/operator-supplied multiaddress, or a descriptor received over an already authenticated connection. The receiver completes peer handshake v1 and verifies its binding. Before treating a connection as eligible for peer exchange or profile federation, it MUST request `descriptor.get`, verify that the signed descriptor's `server_id` matches the authenticated handshake identity, and persist the accepted descriptor high-water mark. Federation v1 `descriptor.get` requests return the sender's current signed descriptor; `peer.list` returns bounded descriptors of peers the sender is currently willing to introduce. If descriptor retrieval or validation fails, the connection MUST NOT be used for federation operations and MUST NOT be introduced to other peers.

An implementation MUST distinguish these results: unavailable endpoint, transport connection failure, peer handshake failure, descriptor signature/identity failure, descriptor expired, sequence rollback/equivocation and local route-policy denial. A failed endpoint may be retried only using bounded backoff and only while permitted by local route policy. V1 does not define DNS-based server-name aliases or retrying through another transport.

Bootstrap peers are seeds, not authorities. A receiver MUST verify every descriptor independently and MUST NOT trust a descriptor merely because it came from a configured or authenticated peer. When config v4 enables automatic dialing, a receiver MUST enqueue a verified, previously unknown descriptor if it passes route/identity policy and resources are available. Operators MAY disable peer exchange, disable automatic dials, or deny server IDs and routes. A configured policy MUST NOT be bypassed by a descriptor or peer introduction. This permits independently operated nodes to form a transitive partial mesh without asserting that connected servers are trustworthy. There is no requirement or attempt to connect every server to every other server.

## 5. JSON diagnostic representation

For human-readable examples only, the object is:

```json
{
  "payload_cbor": "<unpadded-base64url>",
  "signature": "<64-byte-unpadded-base64url>"
}
```

The object is not the signed content. Implementations MUST verify the signature over the decoded exact deterministic-CBOR payload and MUST NOT reserialize JSON to obtain signing bytes.

## 6. Conformance vectors

The positive fixture is [`milestone-4-v1.json`](test-vectors/milestone-4-v1.json), `server_descriptor`. Its validity reference time is Unix second `1700000001`; the fixture includes the public test seed, derived key/ID, endpoint, exact CBOR bytes and signature. Negative vectors MUST include wrong key/ID, altered endpoint, bad signature, unsupported address, expired/future descriptor, unsorted/duplicate endpoint and capability, lower sequence, equal-sequence equivocation, equal-sequence duplicate and valid higher sequence. These fixtures are public test material and MUST NOT be used as production keys.

## 7. Security and privacy

Descriptors reveal endpoints and protocol support to peers. They SHOULD contain no user profile, community membership, private IP from a public deployment, or operator secret. A valid signature does not make an endpoint safe to contact. Implementations MUST enforce allow/deny route rules before dialing and MUST cap descriptor bytes, entry counts, cached records and connection attempts. Logs may include server IDs and endpoint results but MUST NOT include private keys, signed user proofs or message bodies.
