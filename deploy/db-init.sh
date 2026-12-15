#!/bin/sh
# Uses generated private files; does not touch the novel-tts database.
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
[ -r .mysql-admin.cnf ] && [ -r .mysql-init.sql ] || {
    echo 'Missing private database initialization files: .mysql-admin.cnf / .mysql-init.sql' >&2
    exit 1
}
if command -v mysql >/dev/null 2>&1; then
    mysql --defaults-extra-file="$PWD/.mysql-admin.cnf" < .mysql-init.sql
else
    # The official image is used solely as a client; no MySQL server is started.
    docker run --rm --network host --entrypoint mysql \
        --mount "type=bind,src=$PWD/.mysql-admin.cnf,dst=/run/mysql-admin.cnf,readonly" \
        --mount "type=bind,src=$PWD/.mysql-init.sql,dst=/run/mysql-init.sql,readonly" \
        mysql:8.4 --defaults-extra-file=/run/mysql-admin.cnf --execute='source /run/mysql-init.sql'
fi
echo 'applygc database and account initialized. Existing accounts are not assigned a new password.'
