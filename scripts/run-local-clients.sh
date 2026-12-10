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
config_paths=()
server_args=()
client_count=1
generated_config=false

usage() {
	cat >&2 <<EOF
Usage:
  scripts/run-local-clients.sh [CONFIG] [SERVER OPTIONS...]
  scripts/run-local-clients.sh --server CONFIG [--server CONFIG...] [--clients COUNT] [-- SERVER OPTIONS...]

With no arguments, creates or reuses one local server under:
  $default_config
Each --server config starts one independent server process. Use configs with
unique API, health and peer listen addresses, storage paths, and keystores.
--clients COUNT opens that many independent desktop clients, each with a
separate local config/vault directory. The positional CONFIG form remains
available for one server. Options after -- are passed to every server process.

Example:
  scripts/run-local-clients.sh --server ./server-a.json --server ./server-b.json --clients 2
EOF
}

absolute_config_path() {
	local path=$1
	if [[ ! -f "$path" ]]; then
		printf 'Config file not found: %s\n' "$path" >&2
		exit 2
	fi
	(cd -- "$(dirname -- "$path")" && printf '%s/%s\n' "$PWD" "$(basename -- "$path")")
}

while (($# > 0)); do
	case "$1" in
	-h|--help)
		usage
		exit 0
		;;
	--server)
		if (($# < 2)); then
			printf '%s\n' '--server requires a config path.' >&2
			exit 2
		fi
		config_paths+=("$(absolute_config_path "$2")")
		shift 2
		;;
	--clients)
		if (($# < 2)) || [[ ! "$2" =~ ^[0-9]+$ ]] || ((10#$2 < 1 || 10#$2 > 16)); then
			printf '%s\n' '--clients requires a number from 1 to 16.' >&2
			exit 2
		fi
		client_count=$((10#$2))
		shift 2
		;;
	--)
		shift
		server_args=("$@")
		break
		;;
	-*)
		# Preserve the old one-config form where server flags follow CONFIG.
		if ((${#config_paths[@]} == 1)); then
			server_args=("$@")
			break
		fi
		printf 'Unknown launcher option: %s\n' "$1" >&2
		usage
		exit 2
		;;
	*)
		if ((${#config_paths[@]} == 0)); then
			config_paths+=("$(absolute_config_path "$1")")
			shift
			server_args=("$@")
			break
		fi
		printf 'Unexpected argument: %s\n' "$1" >&2
		usage
		exit 2
		;;
	esac
done

if ((${#config_paths[@]} == 0)); then
	config_paths=("$default_config")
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
		cat >"${config_paths[0]}" <<'EOF'
{
  "config_version": 4,
  "identity": {"keystore_path": "./server.key"},
  "storage": {"database_path": "./private/accounts.sqlite"},
  "registration": {"mode": "open"},
  "client_api": {"listen_address": "127.0.0.1:8082"},
  "community": {"display_name": "Acord Local", "federated_membership": "open"},
  "messages": {"max_body_bytes": 1048576},
  "web": {"allowed_origins": ["*"]},
  "network": {"listen_multiaddrs": ["/ip4/127.0.0.1/tcp/0"], "bootstrap_peers": [], "peer_state_path": "./server.peers.json", "peer_exchange_enabled": true, "auto_connect_discovered_peers": true, "allow_private_peer_routes": true, "peer_policy": {"allowlist_server_ids": [], "denylist_server_ids": [], "pinned_peers": []}},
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

server_pids=()
client_pids=()
cleanup() {
	local result=$?
	trap - EXIT INT TERM
	local pid
	for pid in "${client_pids[@]}" "${server_pids[@]}"; do
		if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
			kill -TERM "$pid" 2>/dev/null || true
		fi
	done
	for pid in "${client_pids[@]}" "${server_pids[@]}"; do
		if [[ -n "$pid" ]]; then wait "$pid" 2>/dev/null || true; fi
	done
	exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Background jobs otherwise receive /dev/null as stdin, which prevents the
# server's interactive keystore passphrase prompt from reading this terminal.
for config_path in "${config_paths[@]}"; do
	"$server_binary" run --config "$config_path" "${server_args[@]}" < /dev/tty &
	server_pids+=("$!")
done
if [[ "$generated_config" == true ]]; then
	printf 'Waiting for the local server API at 127.0.0.1:8082...\n'
	api_ready=false
	for _ in {1..100}; do
		if ! kill -0 "${server_pids[0]}" 2>/dev/null; then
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
for ((index = 1; index <= client_count; index++)); do
	client_config_dir="$data_dir/clients/client-$index"
	mkdir -p "$client_config_dir"
	chmod 700 "$client_config_dir"
	XDG_CONFIG_HOME="$client_config_dir" "$client_binary" &
	client_pids+=("$!")
done

printf 'Started %d server(s) and %d independent desktop client(s). Close every desktop window or press Ctrl-C to stop the local session.\n' "${#server_pids[@]}" "$client_count"
active_pids=("${server_pids[@]}" "${client_pids[@]}")
result=0
while ((${#client_pids[@]} > 0)); do
	set +e
	wait -n -p finished_pid "${active_pids[@]}"
	finished_status=$?
	set -e
	for pid in "${server_pids[@]}"; do
		if [[ "${finished_pid:-}" == "$pid" ]]; then
			exit "$finished_status"
		fi
	done
	result=$finished_status
	active_pids=()
	for pid in "${server_pids[@]}" "${client_pids[@]}"; do
		if [[ "$pid" != "${finished_pid:-}" ]]; then active_pids+=("$pid"); fi
	done
	remaining_clients=()
	for pid in "${client_pids[@]}"; do
		if [[ "$pid" != "${finished_pid:-}" ]]; then remaining_clients+=("$pid"); fi
	done
	client_pids=("${remaining_clients[@]}")
done
exit "$result"
