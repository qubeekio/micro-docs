**English** · [Русский](README.ru.md)

![Micro Docs](.github/assets/micro-docs.jpg)

[![v1.0.0](.github/assets/release.svg?v1.0.0)](https://github.com/qubeekio/micro-docs/releases/tag/v1.0.0) [![CI](https://github.com/qubeekio/micro-docs/actions/workflows/ci.yml/badge.svg?branch=1.x)](https://github.com/qubeekio/micro-docs/actions/workflows/ci.yml)

**Micro Docs adds versioned product documentation to [Micro](https://github.com/qubeekio/micro).** Authors can revise several linked pages together. Readers see the previous revisions until an administrator publishes the whole set. Your site renders the pages and navigation. Agents can search the same content through MCP (Model Context Protocol).

The Go library runs inside your Micro application. It shares the host's runtime, database, HTTP listeners and credentials. Its `documents`, `releases` and `publications` collections are private to the module. Generic CMS routes and tools cannot manage them. Don't define collections with those names in your site schema.

[Quick start](#quick-start) · [Publish a page](#publish-a-page) · [Access](#access) · [Preview links](#preview-links) · [Go library](#go-library)

## Quick start

You need access to this private repository, Go 1.27+, a C compiler, pkg-config, libvips development headers, OpenSSL and curl. Use a clean shell without other `APP_*` settings. The [example site](examples/site/main.go) starts Micro with the Docs extension and a local SQLite database.

Micro needs an existing schema directory even if the site has no collections of its own. Create an empty one outside the checkout and disable the management listener for this example:

```sh
git clone --branch 1.x git@github.com:qubeekio/micro-docs.git
cd micro-docs
demo=$(mktemp -d)
export APP_SCHEMA_DIR="${demo:?}/collections" APP_DATA_DIR="$demo/data"
mkdir -p "$APP_SCHEMA_DIR" "$APP_DATA_DIR"
export APP_MANAGE_ENABLED=false
export APP_TOKEN="$(openssl rand -hex 32)"
export APP_EDITOR_TOKEN="$(openssl rand -hex 32)"
go run ./examples/site
```

In another terminal:

```sh
curl -i http://127.0.0.1:8080/readyz
curl -fsS 'http://127.0.0.1:8080/api/v1/docs?locale=en&product=demo'
```

Expect `204 No Content` and `{"documents":[]}`. Stop with Ctrl+C. Run `go run ./examples/site` again in the same shell to reuse `$APP_DATA_DIR/micro.db`. For permanent storage, choose a persistent data directory.

## Publish a page

Connect a Streamable HTTP MCP client to `http://127.0.0.1:8082/editor/mcp`. Configure `Authorization: Bearer <editor-token>` using the value of `APP_EDITOR_TOKEN` from the first shell. Use the client's secret store, not a prompt. Keep the admin token out of the author's client.

Call `create_page` with these arguments:

```json
{"product":"demo","locale":"en","slug":"start","title":"First steps","markdown":"Welcome to **Demo**."}
```

The public list is still empty. Call `validate_pages` with the **string ID** and **numeric revision** returned by `create_page` in place of `"1"` and `1`. After review, an administrator calls `publish_pages` at the same endpoint with `APP_TOKEN` and the same arguments.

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

| Default listener | Route | Access |
| --- | --- | --- |
| Public, `127.0.0.1:8080` | `GET /api/v1/docs`, `GET /api/v1/docs/catalog`, `POST /mcp` | Published content across products, no credentials |
| Public, `127.0.0.1:8080` | `GET /api/v1/docs/preview/content` | One revision, with a preview token |
| Private MCP, `127.0.0.1:8082` | `/editor/mcp` | Micro editor or admin token |

The private listener's `/mcp` is Micro's generic CMS endpoint. Use `/editor/mcp` for Docs. Editors can read and edit drafts, restore revisions, validate batches, prepare release notes and issue previews when enabled. Admins can also publish and retire pages, publish releases, create documentation generations and change guide navigation.

By default, both roles can work across all products. To restrict `/editor/mcp`, replace `Extension()` with `microdocs.ExtensionForProducts(editorProducts, adminProducts)`. Supply two `[]string` lists of product names. An empty list denies access for that role. These lists do not hide published pages or restrict direct Go calls.

Host credentials can access other Micro tools for that role. Keep management and MCP private. Micro requires `APP_TOKEN` when either is enabled. `APP_EDITOR_TOKEN` is optional. Use distinct tokens of at least 32 bytes each. For public reads only, disable both private listeners with `APP_MANAGE_ENABLED=false APP_MCP_ENABLED=false`.

Product names and page slugs use lowercase ASCII letters and digits separated by optional single hyphens. `changelog` is reserved as a page slug.

## Preview links

Previews are optional. To enable them, set both Micro settings before startup. For a local frontend running on port 3000:

```sh
export APP_PREVIEW_SECRET="$(openssl rand -hex 32)"
export APP_PREVIEW_URL='http://127.0.0.1:3000/preview'
go run ./examples/site
```

Use a signing secret distinct from both host tokens. Set an absolute HTTPS URL without credentials, query or fragment. HTTP is allowed only on loopback. Your site must serve this page.

`content_preview` takes a page ID and revision. Anyone with the link can read that revision for up to 30 minutes. The frontend must read the token from `#preview=…`, remove the fragment from browser history and call `GET /api/v1/docs/preview/content` with `Authorization: Bearer <preview-token>`. Use a same-origin proxy if needed. Query parameters are rejected. Never send host tokens to the browser or log preview links.

## Go library

For another Go module, configure Git access to the private repository and include `github.com/qubeekio/micro-docs` in `GOPRIVATE`. To pin the v1.0.0 tag:

```sh
export GOPRIVATE="${GOPRIVATE:+$GOPRIVATE,}github.com/qubeekio/micro-docs"
go get github.com/qubeekio/micro-docs@v1.0.0
```

[Embedded example](examples/embedded/main.go) · [Repository interface](types.go)

Import `github.com/qubeekio/micro/core` (Micro 1.2.0) and `github.com/qubeekio/micro-docs`. Load the host configuration with `cfg, err := core.Load()` and check the error. To mount Docs on the enabled Micro listeners, return `core.RunWith(cfg, microdocs.Extension())` from your startup function.

For direct access without HTTP, open one runtime and bind Docs to it:

```go
rt, err := core.OpenWith(cfg, microdocs.Extension())
if err != nil {
	return err
}
defer rt.Close()
docs := microdocs.Bind(rt)
return docs.Publish(ctx, refs)
```

The caller owns the runtime and checks permissions. Use `List` and `Get` with `drafts=false` for public reads. Build `refs` from the IDs and revisions returned by `Save`. The embedded example saves, validates and publishes a page in temporary SQLite. Run it from the repository root:

```sh
go run ./examples/embedded
```

Micro uses `APP_DB_DRIVER=sqlite` by default. For PostgreSQL, MySQL or MariaDB, select `postgres`, `mysql` or `mariadb` and supply `APP_DB_DSN` as a secret. The host needs schema migration and read/write permissions. Changing drivers does not move existing data.

[Contributing](CONTRIBUTING.md) · [Security](SECURITY.md)
