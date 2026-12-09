# Milestone 3 Client Setup

Milestone 3 currently targets Linux. The desktop app and web client share a Svelte frontend and Go WebAssembly identity implementation. Both connect directly to the selected Acord server; the web host serves static files only.

## Build the clients

Requirements: Go version from `go.mod`, Node.js/npm compatible with the lockfile, and on Linux GTK4 and WebKitGTK 6 development packages for Wails.

```sh
cd client/desktop/frontend
npm ci
npm run check
npm run build
```

The production web files are in `client/desktop/frontend/dist/`. Serve that directory using any static HTTPS host. The host does not need an Acord account or API proxy. Browser users must configure the selected server to permit that web origin in `web.allowed_origins`.

Build the native Linux desktop binary from the repository root:

```sh
mkdir -p ./bin
GOCACHE=/tmp/acord-go-cache go build -tags production -o ./bin/acord-client ./client/desktop
```

The desktop shell embeds the built frontend. The Linux desktop stores the encrypted vault in an owner-only file under the user configuration directory and keeps its bounded encrypted read cache in IndexedDB. Export the encrypted vault from the profile controls to move it to another client origin or device. Save the recovery phrase separately as a recovery path.

## Run a local server with the desktop client

From the repository root, run this with no arguments to create or reuse a local config, database and server identity under `$XDG_DATA_HOME/acord/local` (default: `~/.local/share/acord/local`):

```sh
./scripts/run-local-clients.sh
```

On first use, the script initializes an encrypted server identity. Save the recovery phrase it displays and choose a keystore passphrase. To use an existing server config instead, pass its path first; any remaining arguments are passed to the server:

```sh
./scripts/run-local-clients.sh /path/to/acord-v3.json --identity-passphrase-file /path/to/passphrase-file
```

The script builds the Svelte/WebAssembly frontend when dependencies are available, compiles both Go binaries into `bin/`, runs the server with logs in the current terminal, and opens the Wails client in its own window. If `client/desktop/frontend/node_modules` is missing, it runs `npm ci`. For an existing config, pass `--identity-passphrase-file` if you use a private passphrase file; otherwise the server prompts in the terminal. The file follows the server process contract: owner-only permissions and exact passphrase bytes without a trailing newline. Closing the desktop window or pressing Ctrl-C stops the local session.

## Connect to a server

Enter the server API origin, for example `https://chat.example.org`. The client allows plain HTTP only for localhost development. Remote deployments need HTTPS and WebSocket upgrade support (WSS); configure the server to bind the API to loopback behind a TLS reverse proxy. The server ID is derived from its root key and signed identity challenges are verified before the client creates proofs.

Config version 3 enables the client API and creates a default community/channel. Set a unique `client_api.listen_address`, `storage.database_path`, `community.display_name`, `registration.mode`, `messages.max_body_bytes`, and `web.allowed_origins`; see [server client API deployment v1](../architecture/server-client-api-v1.md) for the full schema and security notes. Remote clients must not connect to a plaintext public API listener.

After the first account registers, stop the server and claim the community owner if channel administration is needed:

```sh
acord-server community set-owner --config /path/to/acord.json --user-id acord:usr1:REPLACE_WITH_52_LOWERCASE_BASE32_CHARS
```

The command is idempotent for the current owner and refuses to replace an existing owner. SQLite's exclusive database lock prevents running it against an active server.

## Current prototype limits

Messages and profile text are server-authoritative and are not end-to-end encrypted. The local cache encrypts recent messages and is read-only while offline. Sessions are memory-only and a server restart requires signing in again. Federation, direct messages, attachments and robust offline sending are not implemented in this milestone slice.
