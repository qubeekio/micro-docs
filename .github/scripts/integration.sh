#!/usr/bin/env bash
set -euo pipefail

: "${MICRODOCS_TEST_DSN:?Set MICRODOCS_TEST_DSN to an isolated PostgreSQL database ending in _test}"

# Go exits successfully even if the integration test was skipped or removed.
go test -mod=readonly -count=1 -tags integration -v -run '^TestPostgres$' . |
    awk '{ print } /^--- PASS: TestPostgres / { passed = 1 } END { exit !passed }'
