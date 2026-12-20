#!/usr/bin/env bash
set -euo pipefail

if [[ ${GITHUB_REF_TYPE:-} == tag ]]; then
    pattern='^v1\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rc\.(0|[1-9][0-9]*))?$'
    if [[ ! ${GITHUB_REF_NAME:-} =~ $pattern ]]; then
        echo 'Expected v1.MINOR.PATCH or v1.MINOR.PATCH-rc.N' >&2
        exit 1
    fi
    git -c safe.directory="$PWD" merge-base --is-ancestor HEAD refs/remotes/origin/1.x || {
        echo 'The tagged commit must belong to 1.x' >&2
        exit 1
    }
fi

if [[ $(go list -mod=readonly -m) != github.com/qubeekio/micro-docs ]]; then
    echo 'Unexpected Go module path' >&2
    exit 1
fi
if [[ -n $(go mod edit -print | awk '$1 == "replace"') ]]; then
    echo 'Remove replace directives from go.mod' >&2
    exit 1
fi
