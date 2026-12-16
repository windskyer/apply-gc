#!/bin/sh
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
umask 077
if [ -e .env ]; then
    echo '.env 已存在，保留原配置和密钥。'
    exit 0
fi
command -v openssl >/dev/null
CARD_ENCRYPTION_KEY=$(openssl rand -hex 32)
export CARD_ENCRYPTION_KEY
pending=$(mktemp .env.init.XXXXXX)
trap 'rm -f "$pending"' EXIT HUP INT TERM
awk '
    /^CARD_ENCRYPTION_KEY=/ {print "CARD_ENCRYPTION_KEY=" ENVIRON["CARD_ENCRYPTION_KEY"]; next}
    {print}
' .env.example > "$pending"
# Atomic creation without overwriting another process's configuration.
ln "$pending" .env
echo '已创建 .env，加密密钥已生成。请确认管理员邮箱 ADMIN_USERNAME，设置 ADMIN_PASSWORD，并填写 MySQL、TG、Resend，然后执行 make deploy。'
