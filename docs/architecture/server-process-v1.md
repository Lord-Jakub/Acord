# Acord Server Process, CLI, and Configuration v1

- **Status:** Milestone 1 implementation contract
- **Version:** 1
- **Scope:** Server commands, JSON configuration v1/v2, bootstrap-peer lifecycle, local peer state, startup, readiness and shutdown
- **Related contracts:** [server identity and handshake](../protocols/server-identity-and-handshake-v1.md), [local health API](../protocols/server-health-api-v1.md), [encrypted keystore](server-keystore-v1.md)

This document defines the operator-facing process behavior independently of Go. The command-line and configuration interfaces are stable contracts for v1. A conforming implementation must not require callers to infer behavior from source code.

## 1. Executable and commands

The executable is named `acord-server` and provides these commands:

```text
acord-server identity init --keystore PATH
acord-server identity restore --keystore PATH
acord-server run --config PATH [--identity-passphrase-file PATH]
acord-server database backup --config PATH --destination PATH
```

Unknown commands, missing required flags, duplicate flags, or invalid flag values print a usage error to stderr and exit `2`. Help is available as `acord-server --help` and `acord-server COMMAND --help`; help exits `0` and does not load config or keys. Exit codes are stable across commands: `0` success/normal signal shutdown; `2` command syntax, invalid input or config; `3` recovery phrase, keystore unlock or identity validation failure; `4` filesystem, locking, listener or runtime startup failure. A cancellation during an interactive identity command exits `130` and MUST leave no partial keystore.

### `identity init`

- Requires stdin and stdout to be terminals. It MUST NOT print a recovery phrase into a pipe, redirected file or log.
- Fails without modifying the destination if `PATH` already exists or is a symlink.
- Generates the root recovery phrase and an independent libp2p host-key seed as specified in the identity and keystore contracts.
- Prints the 24 numbered words to the terminal once. It then asks for three randomly selected word positions, selected uniformly without replacement from 1 through 24. Words are case-sensitive lowercase English words. A mismatch aborts without writing a keystore.
- Prompts twice for a non-empty UTF-8 passphrase with terminal echo disabled. A mismatch aborts without writing a keystore.
- Creates the encrypted keystore atomically with owner-only permissions and reports the resulting `server_id` and keystore path. It MUST NOT print the root or host private key.
- Uses an exclusive lock at `<keystore-path>.lock`; another process holding that lock causes exit `4`. A lock file may remain after the lock is released; lock ownership, not file existence, determines whether the keystore is busy.

### `identity restore`

- Requires stdin and stdout to be terminals; it MUST NOT accept the recovery phrase as a command-line argument, environment variable, or redirected input.
- Fails without modifying the destination if `PATH` already exists or is a symlink.
- Prompts for the 24 lowercase English recovery words with echo disabled, validates and derives the root identity using the identity protocol, and generates a new libp2p host-key seed.
- Prompts twice for a non-empty UTF-8 keystore passphrase with echo disabled.
- Creates a new encrypted keystore with `binding_sequence_floor` set to the current Unix second and reports the restored `server_id` and new Peer ID. The `server_id` remains stable; the Peer ID changes.
- Uses the same exclusive `<keystore-path>.lock` behavior as `identity init`.

### `run`

- Requires `--config PATH`.
- If `--identity-passphrase-file` is absent, prompts on a terminal with echo disabled. If stdin is not a terminal, startup fails with exit `3` and an instruction to provide the passphrase file.
- If a passphrase file is provided, it MUST be a regular file, not a symlink, between 1 and 1,024 bytes, valid UTF-8, and accessible only to the service owner (POSIX mode MUST NOT grant group/other access). The file contains the exact passphrase bytes with no newline. Its path is resolved from the process working directory, not the config directory. The file path is not secret; its contents MUST NOT be logged or exposed in diagnostics.
- No command accepts a passphrase as a flag value or reads one from an environment variable.
- Config, keystore, or peer-state validation failures exit `2`; identity unlock/verification failures exit `3`; failure to bind/start required listeners or host services exits `4`; normal shutdown after SIGINT/SIGTERM exits `0`.

### `database backup`

- Requires `--config PATH` and `--destination PATH`; help exits `0` without opening either file.
- Loads the configured SQLite database path and refuses to create a backup if that database does not already exist or is not a regular file. Config versions before v2 do not define a SQLite database and are rejected with exit `2`.
- The Acord server process must be stopped. The command opens the database through the normal adapter and therefore fails with exit `4` if another Acord process owns its exclusive database lock.
- Creates a transactionally consistent SQLite snapshot at the destination using `VACUUM INTO`. The destination parent directory is created with owner-only permissions where absent; existing directories must satisfy the storage permission contract. The backup file is owner-only and synced before publication.
- The destination path is resolved from the process working directory. It MUST NOT identify the source database or an existing file; existing destinations are never overwritten.
- Success prints `Database backup created: PATH` to stdout and exits `0`. Config/argument errors exit `2`; lock, filesystem, SQLite or backup publication errors exit `4`. No account data or secrets are printed.

Restore is an operator procedure, not a command in this CLI version. Stop the server, create a backup of the current database, copy the chosen backup to a temporary file beside the configured database, set the copy to mode `0600`, and atomically rename it over the database. While the server remains stopped, remove stale `-wal` and `-shm` sidecars from the replaced database. Restart the server and verify readiness; normal startup validates and migrates the restored database. Keep the pre-restore copy until the restored server is verified. Never copy a live main database file without SQLite's backup operation.

## 2. Configuration file

The file is UTF-8 JSON as defined by RFC 8259. It MUST be no larger than 1 MiB, contain exactly one JSON object and no trailing data, and have no duplicate object member names. Object member order is insignificant. Unknown fields, invalid types, non-integral numbers, and invalid values are errors. No environment-variable expansion, tilde expansion, or implicit path search occurs. Relative paths resolve against the directory containing the config file.

This document defines the base server process config v1/v2 fields. Config v3 (Milestone 3 API deployment) and v4 (Milestone 4 peer exchange) retain the base fields and are fully specified in [server client API deployment v1](server-client-api-v1.md). A process implementation MUST validate the complete selected version, not validate against a partial base schema.

Only `config_version` and `identity.keystore_path` are required in config v1. Config v2 additionally requires `storage.database_path`. The following example is a complete valid config v2; config v1 remains accepted for servers that do not enable Milestone 2 persistence:

```json
{
  "config_version": 2,
  "identity": {
    "keystore_path": "./server.key"
  },
  "storage": {
    "database_path": "./private/accounts.sqlite"
  },
  "registration": {
    "mode": "open"
  },
  "network": {
    "listen_multiaddrs": ["/ip4/127.0.0.1/tcp/0"],
    "bootstrap_peers": [],
    "peer_state_path": "./server.peers.json",
    "peer_policy": {
      "allowlist_server_ids": [],
      "denylist_server_ids": [],
      "pinned_peers": []
    }
  },
  "health": {
    "listen_address": "127.0.0.1:8081"
  },
  "logging": {
    "level": "info"
  },
  "shutdown_timeout_seconds": 10
}
```

### 2.1 Fields and defaults

| Field | Type | Required | Default and validation |
|---|---|---:|---|
| `config_version` | integer | Yes | `1` or `2`; v2 adds user storage and registration policy |
| `identity.keystore_path` | string | Yes | Non-empty path; must refer to a valid v1 keystore |
| `storage.database_path` | string | v2 | Required for config v2; relative paths resolve against the config directory; parent directory and file must be private to the server user |
| `registration.mode` | string | No, v2 only | `open` (default for local development) or `closed`; config v1 MUST omit this field |
| `network.listen_multiaddrs` | array of strings | No | `["/ip4/127.0.0.1/tcp/0"]`; 1–16 distinct addresses |
| `network.bootstrap_peers` | array of strings | No | Empty; at most 64 distinct multiaddresses |
| `network.peer_state_path` | string | No | Resolved keystore path plus `.peers.json` |
| `network.peer_policy.allowlist_server_ids` | array of strings | No | Empty means open admission; up to 10,000 unique IDs using the exact v1 server-ID syntax |
| `network.peer_policy.denylist_server_ids` | array of strings | No | Empty; up to 10,000 unique IDs; deny is evaluated before allowlist |
| `network.peer_policy.pinned_peers` | array of objects | No | Empty; up to 10,000 entries; each object has unique `server_id` and canonical `peer_id` strings |
| `health.listen_address` | string | No | `127.0.0.1:8081`; host must be `127.0.0.1` or `::1`, port 0–65535 |
| `logging.level` | string | No | `info`; one of `debug`, `info`, `warn`, `error` |
| `shutdown_timeout_seconds` | integer | No | `10`; range 1–120 |

An empty allowlist and empty denylist mean that every reachable peer may attempt the identity handshake. If the allowlist is non-empty, only listed server IDs may complete it. A denylisted ID is always rejected. A `pinned_peers` entry additionally requires the authenticated transport Peer ID to equal that entry for the given server ID.

Config v1 accepts only v1 fields; v2 fields in a v1 object are rejected. Config v2 keeps the v1 server settings and adds the required storage path and optional registration mode. Readers reject unknown fields rather than guessing their meaning. Any future field additions or semantic changes require another config version.

Allowlist and denylist entries MUST be unique. Pinned peer IDs MUST be valid canonical libp2p Peer IDs. A health address uses standard `host:port` syntax; IPv6 loopback is written `[::1]:<port>`.

Existing command names and flag semantics remain stable; changing or removing an existing command or flag requires a documented migration.

Listener multiaddresses in v1 use only literal IPv4/IPv6 plus TCP:

```text
/ip4/<IPv4-address>/tcp/<port>
/ip6/<IPv6-address>/tcp/<port>
```

Port `0` asks the operating system to select an ephemeral port. DNS, QUIC, WebSocket, relay, and other multiaddress components are unsupported in v1. The default binds to loopback. A non-loopback listen address is permitted only when explicitly configured; the operator is responsible for firewall and public-exposure policy.

Each bootstrap address MUST be a supported listener address followed by `/p2p/<PeerID>`, with a non-zero TCP port and canonical libp2p Peer ID. Bootstrap addresses are connection hints; the identity handshake verifies the server identity. An empty list is valid and does not prevent readiness.

## 3. Persistent peer state

The peer-state file stores high-water marks required by the handshake protocol. It contains no secrets. Its v1 JSON representation is:

```json
{
  "format_version": 1,
  "bindings": [
    {
      "server_id": "acord:srv1:<52 lowercase base32 characters>",
      "transport_id": "libp2p",
      "sequence": 1700000000,
      "binding_digest": "<64 lowercase hexadecimal characters>"
    }
  ]
}
```

`binding_digest` is lowercase hexadecimal SHA-256 of the exact signed binding payload CBOR bytes. Records are unique by `(server_id, transport_id)` and sorted by `server_id` ASCII bytes, then `transport_id` ASCII bytes. The file is capped at 10,000 records and 2 MiB. Missing file means an empty state store. Deleting the file intentionally resets rollback history; operators MUST understand this consequence. Invalid JSON, duplicate records, unknown version, excess size, or invalid digest MUST fail startup; implementations MUST NOT silently reset corrupt state because doing so removes rollback protection.

The process MUST obtain an exclusive OS lock at `<keystore-path>.lock` and `<peer-state-path>.lock`; a second process using either path fails with exit `4`. `identity init` and `identity restore` must also obtain the keystore lock before writing. Lock files are owner-only; a leftover lock file without an active OS lock does not prevent startup. A successful new/higher binding is atomically written and synced before the handshake reports success. If the record cap is reached, new server identities are rejected with handshake error `6`; existing identities may update their entry. Create the file with owner-only permissions, reject symlinks, and replace it atomically using the safe-write procedure in the keystore contract.

### 3.1 Config v4 descriptor high-water state

Config v4 extends the same peer-state file to retain server-descriptor rollback protection required by descriptor v1. Its JSON representation uses `format_version: 2`:

```json
{
  "format_version": 2,
  "bindings": [
    {"server_id":"acord:srv1:<52 lowercase base32 chars>","transport_id":"libp2p","sequence":1,"binding_digest":"<64 lowercase hex chars>"}
  ],
  "descriptor_highwater": [
    {"server_id":"acord:srv1:<52 lowercase base32 chars>","sequence":1,"payload_digest":"<64 lowercase hex chars>","expires_at":1800000000}
  ],
  "descriptors": [
    {"server_id":"acord:srv1:<52 lowercase base32 chars>","payload_cbor":"<unpadded base64url>","signature":"<unpadded base64url>","cached_at":1700000000}
  ]
}
```

`bindings` retains exactly the v1 semantics and ordering. `descriptor_highwater` contains at most 4,096 records, unique and sorted by ASCII `server_id` bytes. `sequence` is a positive unsigned 64-bit integer; `payload_digest` is lowercase hexadecimal SHA-256 of the exact deterministic-CBOR descriptor payload; `expires_at` is the accepted descriptor's unsigned Unix-second expiry. The `descriptors` array is a cache of at most 256 complete signed descriptor payloads, unique and sorted by ASCII `server_id` bytes. `payload_cbor` is the exact payload byte sequence encoded as unpadded base64url; `signature` is the exact 64-byte signature encoded the same way; `cached_at` is the Unix-second time it entered or was refreshed in the cache. Every cached descriptor MUST validate and have a matching high-water record with equal sequence and digest. The total peer-state v2 file is capped at 12 MiB. Expired descriptors may be removed from the cache, but their descriptor high-water record MUST remain. An identical sequence/digest is idempotent; lower sequence or equal-sequence different digest is rejected. A valid higher sequence atomically replaces the high-water record and cached payload before the new endpoint is dialed or exposed in peer exchange.

When the 256-entry descriptor cache is full, evict the entry with the oldest `cached_at`, breaking ties by ascending `server_id`; do not evict descriptor high-water records. Cache eviction may require a future seed or peer to reintroduce that server after restart, but it MUST NOT permit sequence rollback. If the high-water record cap is reached, previously unseen descriptor IDs are refused; existing IDs may update their record.

On first startup with config v4 and an existing peer-state v1 file, the server MUST validate it fully, preserve every binding record, add empty `descriptor_highwater` and `descriptors` arrays, atomically persist `format_version: 2` and sync it before opening network listeners. A config v1–v3 process MUST continue using peer-state v1 and MUST NOT write or downgrade a v2 file. Config v4 with a v1 state file performs the one-way migration; corrupt or unsupported state fails startup and MUST NOT be reset automatically. Config v4 cannot downgrade a v2 state file to config v1–v3 because doing so would discard descriptor rollback protection. Operators who intentionally remove the peer-state file reset both handshake and descriptor rollback history and must treat that as a security-sensitive recovery action.

Every accepted descriptor high-water change uses the peer-state lock and the same owner-only atomic safe-write procedure as binding updates. If the high-water record cap is reached, a previously unseen server descriptor is rejected locally and is not cached, forwarded or dialed; existing IDs may update their record. This is a local capacity decision, not a negative claim about the remote server. This persisted high-water state is not an endpoint trust list: local route, allowlist and denylist policy is still applied at every dial.

## 4. Startup and readiness lifecycle

1. Parse flags and validate the complete JSON configuration. Invalid config exits `2` before opening network listeners.
2. Bind the configured health listener. During initialization, `/healthz` reports liveness and `/readyz` reports `not_ready`.
3. Read and decrypt the keystore, verify the root identity, derive the server ID and libp2p host identity, and load/lock peer state. Identity failure exits `3`; local file or state-lock errors exit `4`.
4. For config v2–v4, open and exclusively lock the SQLite database, apply migrations, validate the schema and construct the local identity/registration core. Database or migration failure exits `4` before readiness. Config v1 does not open a user database.
5. Create the libp2p host identity and derive its Peer ID. Host-key or adapter initialization failure exits `4`.
6. Create a new signed local server-peer binding on every process start, using `sequence = issued_at = current Unix second`, requiring the value to be greater than the stored floor. If the wall clock has not advanced beyond the floor, wait until it has. Persist the updated encrypted keystore before listening for peer handshakes. While running, renew the binding when 30 days or less remain and persist its new sequence floor.
7. Bind the libp2p listeners and install the v1 handshake handler. Network listener failure exits `4`. Begin bootstrap-peer dialing asynchronously. The server becomes ready when local listeners, handlers and any configured v2 local storage are available; it does not wait for any peer to connect.

Runtime logs are structured JSON written to stderr. They include timestamp, severity and message, and may include non-sensitive context. On successful network startup, an info record MUST include the Acord `server_id`, canonical libp2p `peer_id`, and active listen multiaddresses (including the `/p2p/<PeerID>` component) so an operator can configure another node's bootstrap address. Logs MUST NOT include passphrases, recovery words, private key bytes, message contents, or full config/keystore contents. Log fields are diagnostic and are not a stable machine API; use the health API for machine status.

## 5. Bootstrap and reconnect behavior

For each configured bootstrap address, attempt a dial immediately after the host is ready. On transient dial failure, timeout, stream reset, or disconnect, retry indefinitely with exponential backoff: 1, 2, 4, 8, 16, then 30 seconds maximum. Apply independent uniform jitter from 80% through 120% of the current delay. A successful handshake resets the delay to 1 second; a later disconnect starts retrying from that delay.

Do not retry without operator intervention after a permanent handshake rejection: invalid identity/binding, pinned-peer mismatch, allow/deny policy rejection, malformed protocol message, or unsupported protocol version. Resource-limit error `6`, temporary internal error `7`, connection refusal, and timeout use the transient retry schedule. Each dial/handshake attempt is bounded by the handshake's 10-second deadline. Shutdown cancels retry timers and in-flight dials.

An accepted connection remains managed by libp2p after the handshake stream closes. Incoming peers follow the same handshake and policy checks. Failed or disconnected peers do not make the local server unready.

## 6. Graceful shutdown

On SIGINT or SIGTERM, transition to not-ready immediately, stop accepting new application handshakes, cancel bootstrap retries and in-flight handshakes, then close the libp2p host and the configured SQLite database. Keep the health listener available during cleanup: `/healthz` returns `shutting_down` and `/readyz` returns `not_ready`. Close the health listener after cleanup or when `shutdown_timeout_seconds` elapses, whichever comes first. Normal signal shutdown exits `0`; a cleanup timeout is logged and the process still exits `0` after closing remaining listeners.

## 7. Conformance

Conformance requires tests for command exit codes and secret handling; valid/invalid config including duplicate JSON keys and path resolution; both interactive and secret-file unlock paths; startup readiness transitions; two local nodes with configured bootstrap addresses; bootstrap retry and permanent rejection behavior; persisted peer sequence and corrupt state; signal shutdown; and health responses during startup, ready operation and shutdown.
