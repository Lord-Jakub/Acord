#!/usr/bin/env bash
set -Eeuo pipefail

repo_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
frontend_dir="$repo_dir/client/desktop/frontend"
binary_dir="$repo_dir/bin"
server_binary="$binary_dir/acord-server"
client_binary="$binary_dir/acord-client"
go_cache_dir="${TMPDIR:-/tmp}/acord-go-cache"
data_dir="${XDG_DATA_HOME:-${HOME:?HOME must be set}/.local/share}/acord/local"
default_config="$data_dir/server.json"

usage() {
	cat >&2 <<EOF
Usage: scripts/run-local-clients.sh [CONFIG] [SERVER OPTIONS...]

With no arguments, creates or reuses a local server under:
  $default_config
On first use it initializes an encrypted server identity interactively.
An optional CONFIG path overrides that default. Remaining options are passed
to acord-server run (for example, --identity-passphrase-file PATH).
EOF
}

if [[ "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
	usage
	exit 0
fi

generated_config=false
if (($# > 0)) && [[ "$1" != -* ]]; then
	config_path=$1
	shift
	if [[ ! -f "$config_path" ]]; then
		printf 'Config file not found: %s\n' "$config_path" >&2
		exit 2
	fi
	config_path=$(cd -- "$(dirname -- "$config_path")" && printf '%s/%s\n' "$PWD" "$(basename -- "$config_path")")
else
	config_path=$default_config
	generated_config=true
fi

if ! command -v go >/dev/null 2>&1 || ! command -v npm >/dev/null 2>&1; then
	printf 'Go and npm are required.\n' >&2
	exit 2
fi

mkdir -p "$binary_dir"
if [[ ! -d "$frontend_dir/node_modules" ]]; then
	npm --prefix "$frontend_dir" ci
fi
npm --prefix "$frontend_dir" run build

(
	cd "$repo_dir"
	GOCACHE="$go_cache_dir" go build -o "$server_binary" ./cmd/acord-server
	GOCACHE="$go_cache_dir" go build -tags production -o "$client_binary" ./client/desktop
)

if [[ "$generated_config" == true ]]; then
	mkdir -p "$data_dir/private"
	chmod 700 "$data_dir" "$data_dir/private"
	if [[ ! -e "$config_path" ]]; then
		cat >"$config_path" <<'EOF'
{
  "config_version": 3,
  "identity": {"keystore_path": "./server.key"},
  "storage": {"database_path": "./private/accounts.sqlite"},
  "registration": {"mode": "open"},
  "client_api": {"listen_address": "127.0.0.1:8082"},
  "community": {"display_name": "Acord Local"},
  "messages": {"max_body_bytes": 1048576},
  "web": {"allowed_origins": ["*"]},
  "network": {"listen_multiaddrs": ["/ip4/127.0.0.1/tcp/0"], "bootstrap_peers": [], "peer_state_path": "./server.peers.json", "peer_policy": {"allowlist_server_ids": [], "denylist_server_ids": [], "pinned_peers": []}},
  "health": {"listen_address": "127.0.0.1:8081"},
  "logging": {"level": "info"},
  "shutdown_timeout_seconds": 10
}
EOF
		chmod 600 "$config_path"
	fi
	if [[ ! -e "$data_dir/server.key" ]]; then
		printf 'Creating your local server identity. Save the recovery phrase shown by the next step.\n'
		"$server_binary" identity init --keystore "$data_dir/server.key" < /dev/tty
	fi
fi

server_pid=
client_pid=
cleanup() {
	local result=$?
	trap - EXIT INT TERM
	if [[ -n "$client_pid" ]] && kill -0 "$client_pid" 2>/dev/null; then
		kill -TERM "$client_pid" 2>/dev/null || true
		wait "$client_pid" 2>/dev/null || true
	fi
	if [[ -n "$server_pid" ]] && kill -0 "$server_pid" 2>/dev/null; then
		kill -TERM "$server_pid" 2>/dev/null || true
		wait "$server_pid" 2>/dev/null || true
	fi
	exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Background jobs otherwise receive /dev/null as stdin, which prevents the
# server's interactive keystore passphrase prompt from reading this terminal.
"$server_binary" run --config "$config_path" "$@" < /dev/tty &
server_pid=$!
if [[ "$generated_config" == true ]]; then
	printf 'Waiting for the local server API at 127.0.0.1:8082...\n'
	api_ready=false
	for _ in {1..100}; do
		if ! kill -0 "$server_pid" 2>/dev/null; then
			printf 'The server stopped before its API became ready. See the server error above.\n' >&2
			exit 1
		fi
		if bash -c 'exec 3<>/dev/tcp/127.0.0.1/8082; printf "GET /api/v1/server HTTP/1.0\r\n\r\n" >&3; IFS= read -r -t 1 status <&3; [[ "$status" == *"200"* ]]' 2>/dev/null; then
			api_ready=true
			break
		fi
		sleep 0.2
	done
	if [[ "$api_ready" != true ]]; then
		printf 'Timed out waiting for the local server API at 127.0.0.1:8082.\n' >&2
		exit 1
	fi
fi
"$client_binary" &
client_pid=$!

printf 'Server logs are in this terminal. Close the desktop window or press Ctrl-C to stop the local session.\n'
set +e
wait -n "$server_pid" "$client_pid"
result=$?
set -e
exit "$result"
