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

`make guard` checks the module path and rejects local replacements. `make mod` checks dependency metadata. `make check` verifies formatting, runs vet and tests with and without the race detector. The default tests use temporary storage and local HTTP servers. `make audit` runs govulncheck. `make build` compiles the packages and examples.

## Database checks

`make integration` requires a passing test for each of SQLite, PostgreSQL, MySQL and MariaDB. SQLite uses a temporary file. For each server database, provision a fresh, isolated database ending in `_test`. Inject the following variables through your test environment. Never use a shared database.

| Variable | Format |
| --- | --- |
| `MICRODOCS_TEST_POSTGRES_DSN` | PostgreSQL URL with the database name in the path |
| `MICRODOCS_TEST_MYSQL_DSN` | Go MySQL driver DSN for the MySQL test database |
| `MICRODOCS_TEST_MARIADB_DSN` | Go MySQL driver DSN for the MariaDB test database |

```sh
make integration
```

Run `make ci` for the full sequence, including integration. If you only need a local smoke test, `go run ./examples/embedded` publishes a page in temporary SQLite without opening HTTP ports.

## Review checklist

- Add a regression test for a fix. For publication changes, cover stale revisions and confirm what an anonymous reader sees before and after the operation.
- For access changes, check anonymous readers, the host editor and the host admin. Test disallowed products and empty lists with `ExtensionForProducts`. Confirm that generic CMS tools cannot access module collections. Use synthetic data and throwaway credentials.
- Preserve the `1.x` Go API, MCP tool arguments, HTTP responses and stored data. Discuss incompatible changes first. Include migration and rollback steps for storage changes.
- Keep the [English](README.md) and [Russian](README.ru.md) examples in sync. Run affected examples against a clean database before submitting.

Use a Conventional Commits title such as `fix(store): reject stale page revisions`. Maintainers create version tags manually from `1.x` after CI passes on the selected commit. Merging a pull request does not publish a version.
