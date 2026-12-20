#!/usr/bin/env bash
set -euo pipefail

: "${MICRODOCS_TEST_POSTGRES_DSN:=${MICRODOCS_TEST_DSN:-}}"
: "${MICRODOCS_TEST_POSTGRES_DSN:?Set a dedicated PostgreSQL test DSN}"
: "${MICRODOCS_TEST_MYSQL_DSN:?Set a dedicated MySQL test DSN}"
: "${MICRODOCS_TEST_MARIADB_DSN:?Set a dedicated MariaDB test DSN}"

# Go exits successfully even if the integration test was skipped or removed.
for test in TestSQLite TestPostgres TestMySQL TestMariaDB; do
    go test -mod=readonly -count=1 -tags integration -v -run "^${test}$" . |
        awk -v test="$test" '{ print } /^--- PASS: / && $3 == test { passed = 1 } END { exit !passed }'
done
