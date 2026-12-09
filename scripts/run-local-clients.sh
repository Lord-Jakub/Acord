#!/usr/bin/env bash
set -Eeuo pipefail

repo_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
frontend_dir="$repo_dir/client/desktop/frontend"
binary_dir="$repo_dir/bin"
server_binary="$binary_dir/acord-server"
client_binary="$binary_dir/acord-client"
go_cache_dir="${TMPDIR:-/tmp}/acord-go-cache"

usage() {
	cat >&2 <<'EOF'
Usage: scripts/run-local-clients.sh CONFIG [SERVER OPTIONS...]

Builds the server and Linux desktop client, runs the server in this terminal,
and opens the desktop client in its own window. SERVER OPTIONS are passed to
`acord-server run` (for example, --identity-passphrase-file PATH).
EOF
}

if (($# == 0)) || [[ "$1" == "-h" || "$1" == "--help" ]]; then
	usage
	if (($# == 0)); then
		exit 1
	fi
	exit 0
fi

config_path=$1
shift
if [[ ! -f "$config_path" ]]; then
	printf 'Config file not found: %s\n' "$config_path" >&2
	exit 2
fi
config_path=$(cd -- "$(dirname -- "$config_path")" && printf '%s/%s\n' "$PWD" "$(basename -- "$config_path")")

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
"$client_binary" &
client_pid=$!

printf 'Server logs are in this terminal. Close the desktop window or press Ctrl-C to stop the local session.\n'
set +e
wait -n "$server_pid" "$client_pid"
result=$?
set -e
exit "$result"
