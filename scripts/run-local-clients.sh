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
server_count=1
auto_configs=false
api_ports=()

usage() {
	cat >&2 <<EOF
Usage:
  scripts/run-local-clients.sh [CONFIG] [SERVER OPTIONS...]
  scripts/run-local-clients.sh --servers COUNT [--clients COUNT] [-- SERVER OPTIONS...]
  scripts/run-local-clients.sh --server CONFIG [--server CONFIG...] [--clients COUNT] [-- SERVER OPTIONS...]

With no arguments, creates or reuses one local server under:
  $default_config
--servers COUNT creates or reuses server config files named server.json,
server1.json, server2.json, and so on under $data_dir. Each server gets its
own database, peer state, keystore, API port, and health port. Existing v4
configs are reused; a v3 config is backed up as CONFIG.v3.bak before its
local-test settings are upgraded to v4. Each --server config starts one process using an existing
config; those configs must have unique ports, storage paths, and keystores.
--clients COUNT opens that many independent desktop clients, each with a
separate local config/vault directory. The positional CONFIG form remains
available for one server. Options after -- are passed to every server process.

Example:
  scripts/run-local-clients.sh --servers 3 --clients 4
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
	--servers)
		if (($# < 2)) || [[ ! "$2" =~ ^[0-9]+$ || ${#2} -gt 2 ]] || ((10#$2 < 1 || 10#$2 > 16)); then
			printf '%s\n' '--servers requires a number from 1 to 16.' >&2
			exit 2
		fi
		server_count=$((10#$2))
		auto_configs=true
		shift 2
		;;
	--clients)
		if (($# < 2)) || [[ ! "$2" =~ ^[0-9]+$ || ${#2} -gt 2 ]] || ((10#$2 < 1 || 10#$2 > 16)); then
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

if [[ "$auto_configs" == true ]] && ((${#config_paths[@]} > 0)); then
	printf '%s\n' 'Use either --servers COUNT or one or more --server CONFIG options, not both.' >&2
	exit 2
fi
if ((${#config_paths[@]} == 0)); then
	auto_configs=true
fi
if [[ "$auto_configs" == true ]]; then
	if ! command -v python3 >/dev/null 2>&1; then
		printf 'python3 is required to maintain local server configs.\n' >&2
		exit 2
	fi
	for ((index = 0; index < server_count; index++)); do
		if ((index == 0)); then
			name=server
			server_root="$data_dir"
		else
			name="server$index"
			server_root="$data_dir/$name"
		fi
		config_paths+=("$data_dir/$name.json")
		api_ports+=($((8082 + index * 2)))
		mkdir -p "$server_root/private"
		chmod 700 "$server_root" "$server_root/private"
		if [[ ! -e "${config_paths[-1]}" ]]; then
			if ((index == 0)); then
				key_path='./server.key'
				database_path='./private/accounts.sqlite'
				peer_state_path='./server.peers.json'
			else
				key_path="./$name/server.key"
				database_path="./$name/private/accounts.sqlite"
				peer_state_path="./$name/server.peers.json"
			fi
			display_name='Acord Local'
			if ((index > 0)); then display_name="Acord Local $index"; fi
			cat >"${config_paths[-1]}" <<EOF
{
  "config_version": 4,
  "identity": {"keystore_path": "$key_path"},
  "storage": {"database_path": "$database_path"},
  "registration": {"mode": "open"},
  "client_api": {"listen_address": "127.0.0.1:$((8082 + index * 2))"},
  "community": {"display_name": "$display_name", "federated_membership": "open"},
  "messages": {"max_body_bytes": 1048576},
  "web": {"allowed_origins": ["*"]},
  "network": {"listen_multiaddrs": ["/ip4/127.0.0.1/tcp/0"], "bootstrap_peers": [], "peer_state_path": "$peer_state_path", "peer_exchange_enabled": true, "auto_connect_discovered_peers": true, "allow_private_peer_routes": true, "peer_policy": {"allowlist_server_ids": [], "denylist_server_ids": [], "pinned_peers": []}},
  "health": {"listen_address": "127.0.0.1:$((8081 + index * 2))"},
  "logging": {"level": "info"},
  "shutdown_timeout_seconds": 10
}
EOF
			chmod 600 "${config_paths[-1]}"
		elif grep -Eq '"config_version"[[:space:]]*:[[:space:]]*3([,}]|$)' "${config_paths[-1]}"; then
			if ! command -v python3 >/dev/null 2>&1; then
				printf 'python3 is required to upgrade %s from config v3 to v4.\n' "${config_paths[-1]}" >&2
				exit 2
			fi
			printf 'Upgrading local test config to v4: %s\n' "${config_paths[-1]}"
			python3 - "${config_paths[-1]}" <<'PY'
import json
import os
import shutil
import stat
import sys
import tempfile

path = sys.argv[1]
with open(path, encoding="utf-8") as source:
    config = json.load(source)
if config.get("config_version") != 3:
    raise SystemExit("expected config version 3")
config["config_version"] = 4
config.setdefault("community", {}).setdefault("federated_membership", "open")
network = config.setdefault("network", {})
network.setdefault("peer_exchange_enabled", True)
network.setdefault("auto_connect_discovered_peers", True)
# This launcher creates a local-only development environment where servers
# connect through loopback/private addresses.
network.setdefault("allow_private_peer_routes", True)
backup = path + ".v3.bak"
if not os.path.exists(backup):
    shutil.copy2(path, backup)
mode = stat.S_IMODE(os.stat(path).st_mode)
fd, temp_path = tempfile.mkstemp(prefix=".server-config-", dir=os.path.dirname(path))
try:
    with os.fdopen(fd, "w", encoding="utf-8") as target:
        json.dump(config, target, indent=2)
        target.write("\n")
    os.chmod(temp_path, mode)
    os.replace(temp_path, path)
except BaseException:
    try:
        os.unlink(temp_path)
    except FileNotFoundError:
        pass
    raise
PY
		fi
		# Local instances need loopback/private routes so they can fetch a
		# joining user's signed home profile from another local test server.
		python3 - "${config_paths[-1]}" <<'PY'
import json
import os
import shutil
import stat
import sys
import tempfile

path = sys.argv[1]
with open(path, encoding="utf-8") as source:
    config = json.load(source)
if config.get("config_version") != 4:
    raise SystemExit(f"local launcher requires config v4: {path}")
network = config.setdefault("network", {})
changed = network.get("allow_private_peer_routes") is not True
network["allow_private_peer_routes"] = True
if changed:
    print(f"Enabling private peer routes for local federation: {path}")
    backup = path + ".pre-local-routes.bak"
    if not os.path.exists(backup):
        shutil.copy2(path, backup)
    mode = stat.S_IMODE(os.stat(path).st_mode)
    fd, temp_path = tempfile.mkstemp(prefix=".server-config-", dir=os.path.dirname(path))
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as target:
            json.dump(config, target, indent=2)
            target.write("\n")
        os.chmod(temp_path, mode)
        os.replace(temp_path, path)
    except BaseException:
        try:
            os.unlink(temp_path)
        except FileNotFoundError:
            pass
        raise
PY
	done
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

if [[ "$auto_configs" == true ]]; then
	for ((index = 0; index < server_count; index++)); do
		if ((index == 0)); then
			key_path="$data_dir/server.key"
		else
			key_path="$data_dir/server$index/server.key"
		fi
		if [[ ! -e "$key_path" ]]; then
			printf 'Creating identity for server %d. Save its recovery phrase.\n' "$((index + 1))"
			"$server_binary" identity init --keystore "$key_path" < /dev/tty
		fi
	done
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
wait_for_local_api() {
	local index=$1 api_port=${api_ports[$1]} api_ready=false
	printf 'Waiting for server %d API at 127.0.0.1:%s...\n' "$((index + 1))" "$api_port"
	for _ in {1..100}; do
		if ! kill -0 "${server_pids[$index]}" 2>/dev/null; then
			printf 'Server %d stopped before its API became ready. See the server error above.\n' "$((index + 1))" >&2
			return 1
		fi
		if bash -c 'exec 3<>/dev/tcp/127.0.0.1/'"$api_port"'; printf "GET /api/v1/server HTTP/1.0\r\n\r\n" >&3; IFS= read -r -t 1 status <&3; [[ "$status" == *"200"* ]]' 2>/dev/null; then
			return 0
		fi
		sleep 0.2
	done
	printf 'Timed out waiting for server %d API at 127.0.0.1:%s.\n' "$((index + 1))" "$api_port" >&2
	return 1
}

if [[ "$auto_configs" == true ]]; then
	for ((index = 0; index < server_count; index++)); do
		"$server_binary" run --config "${config_paths[$index]}" "${server_args[@]}" < /dev/tty &
		server_pids+=("$!")
		wait_for_local_api "$index"
	done
	else
	for config_path in "${config_paths[@]}"; do
		"$server_binary" run --config "$config_path" "${server_args[@]}" < /dev/tty &
		server_pids+=("$!")
	done
fi
for ((index = 1; index <= client_count; index++)); do
	client_config_dir="$data_dir/clients/client-$index"
	mkdir -p "$client_config_dir"
	chmod 700 "$client_config_dir"
	XDG_CONFIG_HOME="$client_config_dir" "$client_binary" &
	client_pids+=("$!")
done

if [[ "$auto_configs" == true ]]; then
	for ((index = 0; index < server_count; index++)); do
		printf 'Server %d API: http://127.0.0.1:%s (%s)\n' "$((index + 1))" "${api_ports[$index]}" "${config_paths[$index]}"
	done
fi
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
