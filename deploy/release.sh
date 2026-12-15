#!/bin/sh
# Build a named release, explicitly initialize tables, and wait for health.
# Before running, back up MySQL and keep the previous image/version for rollback.
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
[ "$#" -eq 1 ] || { echo 'Usage: deploy/release.sh VERSION' >&2; exit 1; }
case "$1" in ""|*[!a-zA-Z0-9_.-]*|[.-]*) echo 'Invalid image version' >&2; exit 1;; esac
export APP_VERSION="$1"
docker compose build api
./deploy/preflight.sh
docker compose run --rm --no-deps api ./api -migrate
docker compose up -d --no-build api
attempt=0
until docker compose exec -T api ./api -healthcheck; do
    attempt=$((attempt+1))
    if [ "$attempt" -ge 12 ]; then
        echo 'Release unhealthy; inspect docker compose logs --tail=100 api. No automatic rollback was attempted.' >&2
        exit 1
    fi
    sleep 5
done
# Persist only the successful image version, preserving all other dotenv content.
umask 077
pending=$(mktemp .env.release.XXXXXX)
trap 'rm -f "$pending"' EXIT HUP INT TERM
awk -v version="$APP_VERSION" '
    /^APP_VERSION=/ {if (!found++) print "APP_VERSION=" version; next}
    {print}
    END {if (!found) print "APP_VERSION=" version}
' .env > "$pending"
mv "$pending" .env
echo "Release $APP_VERSION is healthy. Run the acceptance checklist in docs/DEPLOYMENT.md."
