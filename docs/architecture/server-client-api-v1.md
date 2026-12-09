# Server Client API Deployment v1

- **Status:** Config v3 implemented for the documented Linux profile; config v4 specified for Milestone 4
- **Config:** versions 3 and 4
- **Related:** [server process v1](server-process-v1.md), [client/server API v1](../protocols/client-server-api-v1.md), [system design](milestone-3-system-design.md)

Config v3 retains every v2 field and meaning, requires `storage.database_path`, and adds `client_api`, `community`, `messages`, and `web` objects. Config versions 1 and 2 retain their existing behavior; v3-only fields in earlier config are rejected. Unknown fields and duplicate JSON object keys are rejected as in server-process v1.

```json
{
  "config_version": 3,
  "identity": {"keystore_path":"./server.key"},
  "storage": {"database_path":"./private/accounts.sqlite"},
  "registration": {"mode":"open"},
  "client_api": {"listen_address":"127.0.0.1:8082"},
  "community": {"display_name":"Acord Community"},
  "messages": {"max_body_bytes":1048576},
  "web": {"allowed_origins":["*"]},
  "network": {"listen_multiaddrs":["/ip4/127.0.0.1/tcp/0"],"bootstrap_peers":[],"peer_state_path":"./server.peers.json","peer_policy":{"allowlist_server_ids":[],"denylist_server_ids":[],"pinned_peers":[]}},
  "health": {"listen_address":"127.0.0.1:8081"},
  "logging": {"level":"info"},
  "shutdown_timeout_seconds":10
}
```

| Field | Default | Validation/meaning |
|---|---|---|
| `client_api.listen_address` | `127.0.0.1:8082` | host:port syntax; port 0–65535. Loopback default. Non-loopback binding is allowed only as explicit operator choice. Direct remote clients require TLS; normally bind loopback and use a TLS reverse proxy. |
| `community.display_name` | `Acord Community` | Valid UTF-8, 1–128 bytes, no control characters. Used only when migration creates the community; changing config does not rename existing community. |
| `messages.max_body_bytes` | 1048576 | Integer range 1–16777216. Advertised by `/server`; hard maximum 16 MiB. |
| `web.allowed_origins` | `["*"]` | 1–128 exact origins or sole `*`; origins are scheme+host+optional port, no path. Used for browser WebSocket Origin checks. Does not authenticate HTTP clients. |

## Startup and TLS

When config v3 is selected, process binds client API before readiness, opens/migrates SQLite to schema 2, initializes the default community/channel, and starts HTTP routes. Any failure prevents ready state. Health API remains separate and loopback-only. API listener supports plain HTTP for loopback and reverse-proxy ingress; clients MUST reject remote `http`/`ws` URLs. For public access the operator terminates TLS at a reverse proxy and forwards HTTP/WebSocket to loopback. Proxy MUST preserve WebSocket Upgrade, Host, and Origin; do not trust forwarded client IP headers unless an explicit trusted-proxy feature is added in a later config version. The server does not claim TLS when the proxy is misconfigured.

The API listener may bind non-loopback for controlled networks, but remote clients still require HTTPS/WSS; a future direct-TLS mode requires a new configuration contract. Do not expose plaintext API on public interfaces. Operator firewall and proxy configuration are part of deployment responsibility.

## Owner claim command

Add `acord-server community set-owner --config PATH --user-id ID`. It requires a valid config v3 and a stopped server; it acquires the same exclusive database lock, opens the DB, verifies the user exists and has membership, and claims ownership only when no owner is set. Repeating for the same owner succeeds; attempting another owner returns conflict and does not change data. There is no force-transfer flag in M3. Exit codes follow server-process v1: syntax/config 2, storage/lock/runtime 4. Output contains community ID and user ID only. This local command is the recovery route if no owner has yet been claimed; owner succession after a claim is deferred.

## Validation and tests

Configuration tests cover v1/v2 unchanged behavior, v3 defaults and invalid listener/origin/message limits, duplicate/unknown fields and path resolution. Startup tests cover API readiness, migration failure, occupied listener, graceful closure, loopback-only health and HTTP/WebSocket routing. Deployment verification uses a local TLS reverse proxy and confirms static web app connects directly to the configured server. Never include real credentials in examples.

## Milestone 4 server configuration v4

Config v4 retains every v3 field and meaning and adds peer-exchange policy to the `network` object plus a remote-membership admission setting under `community`. Config v1–v3 retain their existing behavior; v4-only fields in earlier config versions are rejected. Unknown fields remain errors.

```json
{
  "config_version": 4,
  "identity": {"keystore_path":"./server.key"},
  "storage": {"database_path":"./private/accounts.sqlite"},
  "registration": {"mode":"open"},
  "client_api": {"listen_address":"127.0.0.1:8082"},
  "community": {"display_name":"Acord Community", "federated_membership":"open"},
  "messages": {"max_body_bytes":1048576},
  "web": {"allowed_origins":["*"]},
  "network": {
    "listen_multiaddrs":["/ip4/127.0.0.1/tcp/0"],
    "bootstrap_peers":[],
    "peer_state_path":"./server.peers.json",
    "peer_exchange_enabled":true,
    "auto_connect_discovered_peers":true,
    "allow_private_peer_routes":false,
    "peer_policy":{"allowlist_server_ids":[],"denylist_server_ids":[],"pinned_peers":[]}
  },
  "health": {"listen_address":"127.0.0.1:8081"},
  "logging": {"level":"info"},
  "shutdown_timeout_seconds":10
}
```

| Field | Type | Default | Validation/meaning |
|---|---|---:|---|
| `config_version` | integer | required | `4`; v4 adds three peer-exchange fields and the federated membership policy. |
| `community.federated_membership` | string | `open` | `open` admits any remote user who completes cross-server proof and has an active home account. `closed` rejects new federated memberships with `membership_closed` (403), but existing members can prove identity and obtain a new session. It does not affect local accounts, existing memberships or current sessions. Values other than `open` or `closed` are invalid. |
| `network.peer_exchange_enabled` | boolean | `true` | When false, do not request `peer.list` and return an empty descriptor list to peer-list requests; descriptor/profile federation operations are unaffected. |
| `network.auto_connect_discovered_peers` | boolean | `true` | When false, validate/cache learned descriptors but do not dial them automatically. Manually configured seeds continue to connect. MUST be false when `peer_exchange_enabled` is false. |
| `network.allow_private_peer_routes` | boolean | `false` | When false, descriptor-based dials, including peer introductions and home-profile lookups, MUST reject loopback, RFC 1918 private IPv4, IPv4/IPv6 link-local and IPv6 unique-local destinations. When true, those routes are eligible subject to all other route/identity policy. Explicit operator-configured seed addresses are operator-authorized for private routes, subject to deny/pinned-peer policy. Unspecified and multicast addresses remain forbidden. |

These settings are local operator controls. They do not alter federation wire behavior or change the meaning of peer identity. Existing `peer_policy` allowlist/denylist and route-policy checks remain enforced before every inbound handshake and outbound dial. For DNS endpoints, route policy MUST be applied to each resolved destination immediately before opening the socket, and the transport MUST dial the same checked destination; checking only the DNS name or a prior resolution is insufficient. The protocol maxima in federation v1 cannot be increased by config. Config v4 state is written using the configured peer-state path; existing sequence/digest high-water marks must survive descriptor cache eviction and process restart. An invalid version/field/combination fails configuration validation before listeners start.

The M4 runbook MUST show two-server manual seeding and a three-server transitive peer exchange using independent local processes. Local tests using loopback/private descriptors set `allow_private_peer_routes` true on each node. It MUST also show that disabling peer exchange, automatic dialing or private peer routes applies after restart and does not erase stored descriptor high-water marks.
