#!/usr/bin/env bash
set -euo pipefail

echo "[run.sh] Starting service"

echo "[run.sh] Running DB migrations"
goose -dir ./db/migrations postgres "${DATABASE_URL}" up

# Stop the container if either process exits, so the platform restarts it
trap 'kill $(jobs -p) 2>/dev/null || true' EXIT
trap exit TERM INT

echo "[run.sh] Starting Go app"
/app/bin/app &

echo "[run.sh] Starting Caddy"
caddy run --config /app/Caddyfile &

wait -n
