#!/bin/sh
# 构建镜像、更新表结构、启动服务并等待健康检查。
# 更新前备份数据库，保留旧镜像。
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
[ "$#" -le 1 ] || { echo '用法：deploy/release.sh [版本号]' >&2; exit 1; }
version=${1:-}
if [ -z "$version" ]; then
    # Let Compose parse dotenv quoting and environment overrides; never source .env.
    compose_environment=$(docker compose config --environment)
    version=$(printf '%s\n' "$compose_environment" | sed -n 's/^APP_VERSION=//p')
    unset compose_environment
fi
case "$version" in ""|*[!a-zA-Z0-9_.-]*|[.-]*) echo '请在 .env 中设置有效的 APP_VERSION，或指定 VERSION。' >&2; exit 1;; esac
export APP_VERSION="$version"
docker compose build apply-gc
./deploy/preflight.sh
docker compose run --rm --no-deps apply-gc ./api -migrate
docker compose up -d --no-build apply-gc
attempt=0
until docker compose exec -T apply-gc ./api -healthcheck; do
    attempt=$((attempt+1))
    if [ "$attempt" -ge 12 ]; then
        echo '启动后健康检查失败，请执行 make logs 查看日志；未自动回滚。' >&2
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
echo "Release $APP_VERSION is healthy. 部署完成，请按 README.md 验证通知和发卡。"
