#!/bin/sh
# Usage: backup.sh /secure/mysql-backup.cnf /secure/backups [database]
# Credentials are read by mysqldump from the protected option file, never argv.
set -eu
umask 077
[ "$#" -ge 2 ] && [ "$#" -le 3 ] || { echo 'Usage: backup.sh MYSQL_OPTION_FILE OUTPUT_DIR [DATABASE]' >&2; exit 1; }
option_file=$1
output_dir=$2
database=${3:-applygc}
case "$option_file" in /*) ;; *) echo 'Use an absolute MySQL option file path.' >&2; exit 1;; esac
case "$database" in ""|*[!a-zA-Z0-9_]*|[0-9]*) echo 'Invalid database name.' >&2; exit 1;; esac
[ -r "$option_file" ] || { echo 'MySQL option file is unreadable.' >&2; exit 1; }
command -v mysqldump >/dev/null
command -v gzip >/dev/null
mkdir -p "$output_dir"
# mktemp avoids filename collisions and removes incomplete dumps on failure.
working_dir=$(mktemp -d "$output_dir/.backup.XXXXXX")
trap 'rm -rf "$working_dir"' EXIT HUP INT TERM
mysqldump --defaults-extra-file="$option_file" --single-transaction --quick \
    --no-tablespaces --set-gtid-purged=OFF --hex-blob --skip-add-locks \
    "$database" > "$working_dir/database.sql"
gzip "$working_dir/database.sql"
file="$output_dir/${database}-$(date -u +%Y%m%dT%H%M%SZ)-$(basename "$working_dir").sql.gz"
mv "$working_dir/database.sql.gz" "$file"
echo "$file"
