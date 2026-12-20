**English** · [Русский](README.ru.md)

![Micro Docs](.github/assets/micro-docs.jpg)

[![CI](https://github.com/qubeekio/micro-docs/actions/workflows/ci.yml/badge.svg?branch=1.x)](https://github.com/qubeekio/micro-docs/actions/workflows/ci.yml)

**Micro Docs stores versioned product documentation in PostgreSQL.** An editor can revise several linked pages and publish them together. Until then, readers see the last published revisions. Your site renders the pages and navigation. Agents can search the same content through MCP (Model Context Protocol).

Use the `microdocs` Go package for direct access from a trusted application, or run `qdocs` for the HTTP API, MCP tools and draft previews. Both use [Micro](https://github.com/qubeekio/micro) for storage. You don't need a separate Micro server.

[Quick start](#quick-start) · [Publish a page](#publish-a-page) · [Access](#access) · [Preview links](#preview-links) · [Go library](#go-library)

## Quick start

You need access to this private repository, Go 1.27+, a C compiler, pkg-config, libvips development headers, OpenSSL and curl. Use an isolated machine with a local PostgreSQL server. The commands assume your current user can create a database over TCP on port 5432. Configure PostgreSQL authentication separately, for example with `.pgpass`.

`qdocs` listens on **all interfaces** on port 8080. Block inbound connections before running this example. Leave loopback ports 18080 and 18081 free for Micro. The preview URL below reserves a destination for your own frontend. You can try the API without running that frontend.

```sh
git clone --branch 1.x git@github.com:qubeekio/micro-docs.git
cd micro-docs
createdb -h 127.0.0.1 -p 5432 microdocs_demo
```

If `createdb` fails, stop and check the connection. Skip it on subsequent runs. In the same terminal, generate local credentials and start the server. Disable database TLS only for this local example.

```sh
export DOCS_DSN='postgres://127.0.0.1:5432/microdocs_demo?sslmode=disable'
export APP_PREVIEW_URL='http://127.0.0.1:3000/preview'
export APP_PREVIEW_SECRET="$(openssl rand -hex 32)"
editor=$(openssl rand -hex 32)
export DOCS_MCP_TOKENS="$(printf '[{"token":"%s","products":["demo"],"scopes":["docs:read","docs:write","docs:publish"]}]' "$editor")"
go run ./cmd/qdocs
```

In another terminal:

```sh
curl -i http://127.0.0.1:8080/up
curl -fsS 'http://127.0.0.1:8080/api/v1/docs?locale=en&product=demo'
```

Expect `204 No Content` and `{"documents":[]}`. Stop the server with Ctrl+C. PostgreSQL keeps your pages.

## Publish a page

Connect a Streamable HTTP MCP client to `http://127.0.0.1:8080/editor/mcp`. Use its secret manager to supply the bearer token from the first shell's `editor` variable. Pass only that token to the client, never the server environment. Keep it out of prompts and configuration files.

Call `create_page` with these arguments:

```json
{"product":"demo","locale":"en","slug":"start","title":"First steps","markdown":"Welcome to **Demo**."}
```

The public list is still empty. Review the draft, then call `validate_pages` and `publish_pages` in order with the same arguments. Replace `"1"` and `1` with the **string ID** and **numeric revision** returned by `create_page`.

```json
{"refs":[{"id":"1","revision":1}]}
```

Read the published page:

```sh
curl -fsS 'http://127.0.0.1:8080/api/v1/docs?locale=en&product=demo&slug=start'
```

Look for `<strong>Demo</strong>` in the decoded `html` field. For Markdown, send `Accept: application/vnd.qubeek.docs+json`. Supply both `product` and `slug` for the full body. Lists omit the body. `locale` must be `en` or `ru`. Use `q` to search or specify `product` and `version=1.0` to select a documentation generation.

A publication can include up to 100 distinct pages. A stale revision blocks the entire batch. Read the changed draft and review it again before retrying. `rollback_page` restores an earlier revision as a draft. `retire_pages` removes pages from publication and keeps the drafts.

`GET /api/v1/docs/catalog?locale=en&product=demo` returns generations, published releases and guide navigation. A generation such as `1.0` can cover several releases such as `1.0.2`. Starting a new generation freezes the previous published pages without publishing pending edits.

## Access

`/mcp` and the public documentation API require no credentials and expose published content across products. Keep `/editor/mcp` on a private network behind TLS. It requires one `Authorization: Bearer …` header. Product restrictions on editor tokens do not hide public pages.

`DOCS_MCP_TOKENS` is a nonempty JSON array. Give each client a unique random token of at least 32 characters, an explicit list of products and `docs:read`. Product names and page slugs use lowercase ASCII letters and digits separated by optional single hyphens. `changelog` is reserved as a page slug.

| Scope | Access for the listed products |
| --- | --- |
| `docs:read` | Read published pages and catalog entries. Required for every token. |
| `docs:write` | Read and edit drafts, inspect history, restore revisions, validate batches and issue previews. |
| `docs:publish` | Read drafts, publish pages and retire published revisions. |
| `releases:write` | Save release notes as drafts. |
| `releases:publish` | Publish a specific release revision. |
| `versions:manage` | Create generations and publish guide navigation. |

The demo combines editing and publishing. In production, give authors and reviewers different tokens. Restart the service after changing grants.

## Preview links

`content_preview` takes a page ID and revision. Anyone with the link can read that revision for up to 30 minutes. The link grants no editing rights. Keep `APP_PREVIEW_SECRET` separate from all MCP tokens and use at least 32 random bytes. Both preview settings are required at startup.

Set `APP_PREVIEW_URL` to a page you control. Use an absolute HTTPS URL without credentials, query or fragment. HTTP is allowed only on loopback. `qdocs` does not serve the preview page. Your frontend must read the token from `#preview=…`, remove the fragment from browser history and call `GET /api/v1/preview/content` with `Authorization: Bearer <preview-token>`. Use a same-origin proxy if needed. Query parameters are rejected. Never send the editor token to the browser or log preview links.

## Go library

For another Go module, configure Git access to the private repository and include `github.com/qubeekio/micro-docs` in `GOPRIVATE`. To pin the v1.0.0 tag:

```sh
export GOPRIVATE="${GOPRIVATE:+$GOPRIVATE,}github.com/qubeekio/micro-docs"
go get github.com/qubeekio/micro-docs@v1.0.0
```

[Embedded example](examples/embedded/main.go) · [Repository interface](types.go)

To run the example from this repository, give it a fresh database ending in `_example`:

```sh
createdb -h 127.0.0.1 -p 5432 microdocs_example && \
  MICRODOCS_EXAMPLE_DSN='postgres://127.0.0.1:5432/microdocs_example?sslmode=disable' \
  go run ./examples/embedded
```

`microdocs.Open(ctx, dsn)` opens PostgreSQL without HTTP listeners. Call `defer store.Close()` after a successful open. Use `List` and `Get` with `drafts=false` for public reads. The Go caller is responsible for authorization. `Save` returns the revision you need for `Validate` and `Publish`.

For the full service, import `github.com/qubeekio/micro-docs/server` and call `server.Run(ctx, dsn, grants, previewSecret, previewURL)`. The four strings correspond to `DOCS_DSN`, `DOCS_MCP_TOKENS`, `APP_PREVIEW_SECRET` and `APP_PREVIEW_URL`, in that order. Run it in its own process because the embedded preview listeners handle process signals. See [qdocs](cmd/qdocs/main.go).

[Contributing](CONTRIBUTING.md) · [Security](SECURITY.md)
