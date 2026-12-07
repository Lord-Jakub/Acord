# Development Setup

## Requirements

- Go 1.26 or newer.
- GNU Make.
- Git.

The current implementation uses Unix `flock`, `O_NOFOLLOW`, POSIX mode bits and effective-user ownership checks. Linux is the exercised platform; equivalent Windows locking and ACL support is not implemented, so Windows is not yet a supported runtime target.

Milestone 1 pins Go libp2p, deterministic CBOR, BIP-39, `x/crypto` and `x/term`; see [ADR-001](../decisions/ADR-001-go-and-libp2p.md) for versions and dependency rationale.

## Commands

From the repository root:

```sh
make check       # formatting check, tests, go vet and build
make fmt         # format Go source files
make run ARGS="--help" # show server commands
```

CI runs `make check` for pushes and pull requests. TiddlyWiki source validation and documentation link checking are not yet automated.

## Starting one server

Initialize an encrypted server identity interactively. The command displays the recovery phrase once and asks you to confirm three randomly selected words. Store the phrase offline; it is required to recover the same `server_id` after losing the keystore.

```sh
go run ./cmd/acord-server identity init --keystore ./server.key
```

Create `server.json` next to the keystore:

```json
{
  "config_version": 1,
  "identity": { "keystore_path": "./server.key" },
  "network": {
    "listen_multiaddrs": ["/ip4/127.0.0.1/tcp/0"],
    "bootstrap_peers": [],
    "peer_policy": {
      "allowlist_server_ids": [],
      "denylist_server_ids": [],
      "pinned_peers": []
    }
  },
  "health": { "listen_address": "127.0.0.1:8081" },
  "logging": { "level": "info" },
  "shutdown_timeout_seconds": 10
}
```

For unattended startup, put the exact UTF-8 passphrase bytes (without a newline) in a regular owner-only file and pass its path. Keep the file accessible only to the service owner.

```sh
chmod 600 ./server.pass
go run ./cmd/acord-server run --config ./server.json --identity-passphrase-file ./server.pass
```

The config, keystore and passphrase-file paths are resolved relative to the process working directory only where the process contract says so: config paths are relative to the config file's directory; the passphrase-file path is relative to the working directory. The health listener binds to loopback and exposes `/healthz` and `/readyz`. Server startup logs include the active `/p2p/<PeerID>` address, which can be added to another server's `network.bootstrap_peers` list. See the [server process contract](../architecture/server-process-v1.md) for exact behavior.

Restore the same Acord server identity with a new transport identity after machine-key loss:

```sh
go run ./cmd/acord-server identity restore --keystore ./restored-server.key
```

The command reports the preserved `server_id` and new Peer ID. This implementation is a server/network foundation; user registration, persistence and messaging are later milestones.
