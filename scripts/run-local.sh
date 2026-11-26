#!/usr/bin/env bash
# Start the MCP server locally (e.g. for Claude Code or a -check) with credentials from an env file
# (default: .env.local in the repo, keys as in .env.sample). The 360PLAYER_* names start with a digit,
# so they can't be exported by bash; they are passed with env(1) instead.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
env_file=${PLAYER360_ENV_FILE:-$root/.env.local}
vars=()
while IFS='=' read -r k v; do
    v=${v%$'\r'}; v=${v#\"}; v=${v%\"}
    [[ $k == 360PLAYER_* ]] && vars+=("$k=$v")
done < "$env_file"
exec env "${vars[@]}" "$root/bin/360player-mcp" "$@"
