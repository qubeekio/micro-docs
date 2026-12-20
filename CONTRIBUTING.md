# Contributing to Micro Docs

Branch from `1.x` and open a pull request against `1.x`. Explain what changed, how to reproduce the problem and how you checked the fix. For security concerns, follow the [private reporting instructions](SECURITY.md) instead.

## Local checks

Use the Go toolchain specified in [go.mod](go.mod), Make, Bash, a C compiler, pkg-config and libvips development headers. Run these checks from the repository root:

```sh
make guard
make mod
make check
make audit
make build
```

`make check` verifies formatting, runs vet and tests with and without the race detector. The default tests use temporary storage and local HTTP servers. `make audit` runs govulncheck. For PostgreSQL coverage, use a fresh, isolated database with a name ending in `_test`. `make integration` fails if the test skips. Never point it at a shared database.

```sh
createdb -h 127.0.0.1 -p 5432 microdocs_test && \
  MICRODOCS_TEST_DSN='postgres://127.0.0.1:5432/microdocs_test?sslmode=disable' \
  make integration
```

## Review checklist

- Add a regression test for a fix. For publication changes, cover stale revisions and confirm what an anonymous reader sees before and after the operation.
- For access changes, check public MCP, a token with insufficient scopes and a token for another product. Use synthetic data and throwaway credentials.
- Preserve the `1.x` Go API, MCP tool arguments, HTTP responses and stored data. Discuss incompatible changes first. Include migration and rollback steps for storage changes.
- Keep the [English](README.md) and [Russian](README.ru.md) examples in sync. Run affected examples against a clean database before submitting.

Use a Conventional Commits title such as `fix(store): reject stale page revisions`. Maintainers create version tags manually from `1.x` after CI passes on the selected commit. Merging a pull request does not publish a version.
