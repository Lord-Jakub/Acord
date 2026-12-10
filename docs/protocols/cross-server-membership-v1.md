# Acord Cross-Server Membership v1

- **Status:** Normative Milestone 4 implementation contract; policy decisions recorded in [ADR-007](../decisions/ADR-007-milestone-4-peer-mesh-and-profile-policy.md)
- **Version:** 1 (client API binding `/api/v2`)
- **Participants:** User client, home server and community server
- **Related:** [user identity v1](user-identity-v1.md), [client/server API v1](client-server-api-v1.md), [federation v1](federation-v1.md), [federated community v1](federated-community-v1.md)

## 1. Scope and authority

This contract lets a person use the same user identity registered at a home server to join a community on another server. The community server owns the membership, local role and authorization decision. The home server owns the local account and profile. The user controls the root identity key and proves control directly to the community server; the home server never receives that private key.

The joining client connects directly to the community server over HTTPS/WSS (loopback HTTP/WS is permitted for development). It verifies the community server identity before signing a join proof. A successful join creates a community-scoped session token. It does not create an account on the community server or move the user's home server.

V1 requires an active home-server account attestation to join. The community server requests it over federation v1 and verifies that the attested user key matches the user's signed join proof. Local-only identities are not eligible for cross-server membership in v1. This is the selected Milestone 4 policy recorded in [ADR-007](../decisions/ADR-007-milestone-4-peer-mesh-and-profile-policy.md).

## 2. Identifiers and profile

`user_id` is the canonical user identity v1 identifier, derived from the exact 32-byte `root_public_key`. `community_server_id` and `community_id` are canonical IDs verified under their respective identity contracts. The client obtains a signed home descriptor from the user's home server and sends it to the community server. The community server verifies the descriptor and derives the home `server_id` and endpoint; it MUST NOT trust a user-supplied bare home-server ID or endpoint. It MUST apply `network.allow_private_peer_routes` and all route/deny policies before dialing the home endpoint, including during join and later profile refresh. If a route is forbidden, the operation fails as `home_server_unavailable` and creates no membership.

The community server retrieves the active public account profile and optional normalized avatar from the home server using `user.profile.get` in federation v1. It MUST verify the signed profile response, request nonce, server identity, user key and avatar digest before creating membership. It stores a bounded community-local snapshot for display. The home server remains authoritative; profile freshness and refresh behavior are specified in [federated community v1](federated-community-v1.md).

## 3. Challenge and proof

All signatures use deterministic CBOR bytes and Ed25519. The community server generates a 16-byte challenge ID and 32-byte CSPRNG nonce. A challenge is valid for exactly 120 seconds, is single-use, and binds the community, user key and asserted home server.

The community-server challenge payload is exactly this 10-element CBOR array:

```text
[1, community_server_id, community_id, user_id, root_public_key,
   home_server_id, challenge_id, nonce, issued_at, expires_at]
```

The challenge signature is Ed25519 by the community server root key over:

```text
ASCII("Acord CommunityJoinChallenge v1") || 0x00 || challenge_payload_cbor
```

The client MUST verify that `root_public_key` derives `user_id`, that the community server ID derives from the signed server root key, the signature is valid, `community_id` is the intended community, the asserted home server is the user's expected home server, and the challenge is fresh before signing.

The user proof payload is exactly this 9-element deterministic-CBOR array:

```text
[1, community_server_id, community_id, user_id, home_server_id,
   challenge_id, nonce, issued_at, expires_at]
```

The user signs:

```text
ASCII("Acord CommunityJoin v1") || 0x00 || join_payload_cbor
```

The proof demonstrates control of the `user_id` key for this one community and challenge. It does not authorize actions in other communities, attest operator trust, or change the home-server assignment.

## 4. HTTP API v2 operations

API v2 uses the common HTTPS, JSON, error, CORS, size and request-ID rules from client/server API v1 unless explicitly superseded here. JSON byte strings are unpadded base64url. Request field sets are closed and duplicate JSON object keys are rejected. API v1 endpoints and semantics remain available unchanged during the M4 transition.

| Method and path | Auth | Contract |
|---|---|---|
| `GET /api/v2/server/descriptor` | No | Returns `{payload_cbor,signature}` for the current signed descriptor; bytes are unpadded base64url and follow server descriptor v1. |
| `GET /api/v2/community` | No | Returns the singleton community descriptor with the same fields as the ID-scoped public lookup, so a client entering a server can discover its community ID before confirming the join. |
| `POST /api/v2/communities/{community_id}/join-challenges` | No | Body `{root_public_key,home_server_descriptor:{payload_cbor,signature}}`. Derive `user_id`. If federated admission is closed and the user has no active membership, return `membership_closed` (403) and create no challenge. An existing active member may obtain a fresh challenge/session while admission is closed. Otherwise verify/cache the descriptor, derive `home_server_id`, then return `{version,community_server_id,community_id,user_id,root_public_key,home_server_id,challenge_id,nonce,issued_at,expires_at,community_server_root_public_key,server_signature}`. |
| `POST /api/v2/communities/{community_id}/memberships` | No | Body `{challenge_id,signature}`. Recheck federated admission before proof completion. If closed and the user still has no active membership, consume the outstanding challenge and return `membership_closed` (403) without creating membership. Returns `201 {membership,session}` on first join; same user/community returns `200` with existing membership and a new scoped session if proof is valid. |
| `GET /api/v2/communities/{community_id}/membership` | Yes | Current caller's membership or 404. |
| `DELETE /api/v2/communities/{community_id}/membership` | Yes | Leaves this community; returns 204. Repeated leave for a valid session returns 204. |
| `DELETE /api/v2/communities/{community_id}/session` | Yes | Revokes only the caller's current scoped session; returns 204. It does not leave the community. |

`membership` has exactly `{community_id,user_id,home_server_id,role,joined_at_ms,profile}`. `role` is `member`, `admin` or `owner` as defined by community messaging v1. `profile` has exactly `{user_id,home_server_id,username,display_name,bio,registered_at_ms,profile_updated_at_ms,account_status,avatar_available,profile_observed_at_ms}`; avatar bytes are served by the scoped API route in federated community v1. `session` has `{token,created_at_ms,expires_at_ms}` and follows the random opaque token rules in client/server API v1, but is scoped to the community server and this community.

The server MUST verify the home descriptor before issuing the challenge and verify the proof against the exact outstanding challenge before the federation lookup. The accepted descriptor and endpoint are stored in the bounded challenge state. The server MUST consume a known challenge atomically before signature verification so invalid proof cannot be guessed repeatedly. A valid proof with an unavailable, missing, expired, disabled or mismatched home profile is rejected. Membership creation, snapshot persistence and the currently valid home descriptor required for later profile refresh are atomic. At most one membership exists per `(community_id,user_id)`; concurrent joins return the same membership state and do not duplicate events or roles.

The active-account check occurs during join and when an existing member obtains a new session through this flow. Community operators control whether new cross-server joins are open or closed using config v4 `community.federated_membership`; the default is `open`. Open admission means any user who passes the proof and active-home-account checks may join. V1 has no invite list or per-user remote admission rule. Closing admission rejects new members, but an existing active member may prove their identity and obtain a new session; closed admission does not remove existing members or invalidate their current sessions. V1 defines no home-server event that revokes remote memberships or sessions after a user account is later disabled. Such membership remains active until the community server removes/suspends it under local policy or the user leaves. A profile refresh that receives `not_found` for the member's home account returns `home_profile_invalid` to the authenticated community member, keeps the previous snapshot, and does not change membership state.

## 5. Membership state and authorization

The membership lifecycle is `absent -> active -> left`. A later rejoin creates a new `joined_at_ms` and active membership; v1 does not preserve a leave history in public API responses. The user may leave only their own membership. V1 defines no remote moderation endpoint; any local administrative removal behavior is outside this protocol. Rejoining after removal follows current open/closed admission and requires a fresh proof.

Successful registration at a home server does not automatically join any remote community. The user must confirm the community server ID, community name, advertised `federated_membership` state and home server identity in the client before signing. Membership credentials MUST NOT be sent to a different community or server than those bound into the challenge.

## 6. Challenge and profile handling

- Challenge state is in memory, finite, single-use and cleared at community-server restart. Expiry is `now >= expires_at`.
- The challenge lifetime is exactly 120 seconds. Client/server clock skew rules are ±300 seconds, as in user identity v1.
- Home profile lookup uses a fresh 32-byte nonce over an authenticated federation connection to the endpoint in the verified descriptor. The community server verifies the signed response and stores only the public snapshot and normalized avatar required for community display.
- The community server MUST rate-limit join challenge creation by source and user ID and home-profile lookups by authenticated home server. It MUST apply finite concurrency, response-size and avatar decode limits.
- The profile snapshot is not a transferable credential. It MUST NOT be used as evidence in another community or as proof of user key possession.

## 7. Errors

API v2 uses client/server API v1's common error shape and codes, plus:

| Code | HTTP | Meaning |
|---|---:|---|
| `challenge_expired` | 409 | Challenge expired, consumed or has the wrong purpose. Obtain a fresh challenge. |
| `proof_invalid` | 400 | User proof does not match the challenge or identity key. Do not retry unchanged. |
| `home_server_unavailable` | 503 | The home server could not be authenticated or queried; no membership was created. Retry after bounded backoff with a fresh challenge. |
| `home_profile_invalid` | 403 | Home profile signature, account status, user key or avatar does not satisfy the contract. Do not retry unchanged. |
| `membership_closed` | 403 | Community operator has closed new federated admission; no membership was created. Retry only after the community reopens admission and with a fresh challenge. |

Unknown, disabled and unavailable home accounts MUST NOT be distinguished in client-visible details beyond the codes above where that would disclose account existence to an unauthenticated observer. Internal logs may record safe error categories but not proof signatures, nonces, avatar bytes or user private material.

## 8. Compatibility and tests

API v1 stays unchanged. API v2 is a separate major path because it introduces community-scoped identity and authorization semantics. A v1 client MUST NOT be redirected to v2 or have local-account operations silently reinterpreted. Unknown v2 fields are rejected. A future breaking membership-state, signature or authority change requires `/api/v3` or a separately versioned protocol.

Conformance tests MUST cover valid join, wrong community/server/home ID, incorrect user key/ID, bad/modified signature, wrong nonce, expiry/future challenge, replay/consumed challenge, concurrent completion, known and unknown home server, invalid home profile, disabled account, avatar mismatch/oversize, duplicate join, open/closed admission including closure between challenge and completion, closed admission for an existing member with session renewal, leave/rejoin, scoped session access, cross-community token rejection and challenge/profile rate limits. The positive challenge and join proof fixture is `community_join` in [`milestone-4-v1.json`](test-vectors/milestone-4-v1.json), valid at Unix second `1700000001`. Two independent servers and one client implementation MUST reproduce the same signature bytes from published fixtures.

## 9. Selected Milestone 4 policy

Every joining user MUST have an active home-server account. The community uses the home-server profile snapshot without community-specific username/avatar overrides. Profile views refresh automatically on open as defined in [federated community v1](federated-community-v1.md); a failed refresh preserves and labels the last verified snapshot. These are Milestone 4 product decisions, not configurable protocol variants. Changing profile authority or allowing local-only identities requires a new protocol version or explicit compatible extension.
