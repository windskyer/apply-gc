#!/bin/sh
# 部署前检查 .env 和 Docker，不输出密码或密钥。
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
[ -f .env ] || { echo '缺少 .env，请先执行 make init 并填写配置。' >&2; exit 1; }
command -v docker >/dev/null
command -v curl >/dev/null
docker compose version >/dev/null
docker info >/dev/null 2>&1
docker compose config --quiet
# 使用 Compose 读取 .env，不执行 source，也不打印完整配置。
docker compose run --rm --no-deps --entrypoint sh apply-gc -ec '
    [ "${#CARD_ENCRYPTION_KEY}" -eq 64 ]
    case "$CARD_ENCRYPTION_KEY" in *[!0-9a-fA-F]*) exit 1;; esac
    if [ -n "${ADMIN_USERNAME:-}" ]; then
        printf "%s\n" "$ADMIN_USERNAME" | grep -Eq "^[^@[:space:]]+@[^@[:space:]]+[.][^@[:space:]]+$" || {
            echo "ADMIN_USERNAME 必须是邮箱地址" >&2
            exit 1
        }
    fi
    if [ -n "${ADMIN_PASSWORD:-}" ]; then
        [ "${#ADMIN_PASSWORD}" -ge 8 ] || { echo "ADMIN_PASSWORD 至少需要 8 个字符" >&2; exit 1; }
        case "$ADMIN_PASSWORD" in replace-*|REPLACE_*) exit 1;; esac
    else
        [ "${#ADMIN_TOKEN}" -ge 32 ]
    fi
    for key in MYSQL_PASSWORD CARD_ENCRYPTION_KEY; do
        value=$(printenv "$key")
        case "$value" in ""|replace-*|REPLACE_*) echo "未配置：$key" >&2; exit 1;; esac
    done
    [ -n "$TG_BOT_TOKEN" ] && [ -n "$TG_CHAT_ID" ] && [ -n "$TG_ADMIN_IDS" ]
    [ -n "$RESEND_API_KEY" ] && [ -n "$RESEND_FROM_EMAIL" ]
' || { echo '部署检查失败，请核对 .env 中的数据库、TG、Resend 和密钥配置。' >&2; exit 1; }
echo '配置检查通过，启动后请验证数据库、Telegram 和邮件投递。'
