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
ADMIN_TOKEN=$(openssl rand -hex 32)
GC_CALLBACK_SECRET=$(openssl rand -hex 32)
export CARD_ENCRYPTION_KEY ADMIN_TOKEN GC_CALLBACK_SECRET
pending=$(mktemp .env.init.XXXXXX)
trap 'rm -f "$pending"' EXIT HUP INT TERM
awk '
    /^CARD_ENCRYPTION_KEY=/ {print "CARD_ENCRYPTION_KEY=" ENVIRON["CARD_ENCRYPTION_KEY"]; next}
    /^ADMIN_TOKEN=/ {print "ADMIN_TOKEN=" ENVIRON["ADMIN_TOKEN"]; next}
    /^GC_CALLBACK_SECRET=/ {print "GC_CALLBACK_SECRET=" ENVIRON["GC_CALLBACK_SECRET"]; next}
    {print}
' .env.example > "$pending"
# Atomic creation without overwriting another process's configuration.
ln "$pending" .env
echo '已创建 .env，三个密钥已生成。请填写 MySQL、TG、Resend，放入 web/qr.jpg，然后 make deploy。'
