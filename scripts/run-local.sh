#!/usr/bin/env bash
# Start the MCP server locally (e.g. for Claude Code or a -check) with credentials from an env file
# (default: .env.local in the repo, keys as in .env.sample).
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
env_file=${PLAYER360_ENV_FILE:-$root/.env.local}
while IFS='=' read -r k v; do
    v=${v%$'\r'}; v=${v#\"}; v=${v%\"}
    [[ $k == PLAYER360_* ]] && export "$k=$v"
done < "$env_file"
exec "$root/bin/360player-mcp" "$@"
