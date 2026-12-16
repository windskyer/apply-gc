#!/bin/sh
# Validate deployment inputs without printing credentials or changing the server.
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
[ -f .env ] || { echo 'Missing .env; copy .env.example and configure it.' >&2; exit 1; }
[ -s web/qr.jpg ] || { echo 'Missing web/qr.jpg; install the actual payment QR image.' >&2; exit 1; }
command -v docker >/dev/null
command -v curl >/dev/null
docker compose version >/dev/null
docker info >/dev/null 2>&1
docker compose config --quiet
# Use Compose's dotenv parser, not shell source/eval. Do not emit the environment.
docker compose run --rm --no-deps --entrypoint sh api -ec '
    [ "${#CARD_ENCRYPTION_KEY}" -eq 64 ]
    case "$CARD_ENCRYPTION_KEY" in *[!0-9a-fA-F]*) exit 1;; esac
    [ "${#ADMIN_TOKEN}" -ge 32 ] && [ "${#GC_CALLBACK_SECRET}" -ge 32 ]
    for key in MYSQL_PASSWORD ADMIN_TOKEN GC_CALLBACK_SECRET CARD_ENCRYPTION_KEY; do
        value=$(printenv "$key")
        case "$value" in ""|replace-*|REPLACE_*) echo "Unconfigured: $key" >&2; exit 1;; esac
    done
    [ -n "$TG_BOT_TOKEN" ] && [ -n "$TG_CHAT_ID" ] && [ -n "$TG_ADMIN_IDS" ]
    [ -n "$RESEND_API_KEY" ] && [ -n "$RESEND_FROM_EMAIL" ]
' || { echo 'Preflight failed. Check required settings (values were not printed).' >&2; exit 1; }
echo 'Preflight passed. This does not test MySQL, mail delivery, or Telegram end to end.'
