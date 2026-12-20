package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	"github.com/qubeekio/micro-docs"
	"github.com/qubeekio/micro-docs/internal/transport"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

var generation = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

func handler(repo microdocs.Repository, editor http.Handler, preview previewClient) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /up", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.Handle("/mcp", transport.MCP(repo, false))
	mux.Handle("/editor/mcp", editor)
	if catalog, ok := repo.(microdocs.Catalog); ok {
		mux.HandleFunc("GET /api/v1/docs/catalog", func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			product, locale := q.Get("product"), q.Get("locale")
			if (locale != "ru" && locale != "en") || len(product) > 100 {
				w.WriteHeader(400)
				return
			}
			versions, err := catalog.Versions(r.Context(), product)
			if err != nil {
				failure(w, err)
				return
			}
			releases, err := catalog.Releases(r.Context(), product, locale, false)
			if err != nil {
				failure(w, err)
				return
			}
			if versions == nil {
				versions = []microdocs.Version{}
			}
			if releases == nil {
				releases = []microdocs.Release{}
			}
			guides := []microdocs.GuideConfig{}
			if store, ok := repo.(microdocs.GuideStore); ok {
				rows, err := store.Guides(r.Context(), product, locale)
				if err != nil {
					failure(w, err)
					return
				}
				guides = append(guides, rows...)
			}
			respond(w, map[string]any{"versions": versions, "releases": releases, "guides": guides})
		})
	}
	mux.HandleFunc("GET /api/v1/docs", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		f := microdocs.Filter{Locale: q.Get("locale"), Product: q.Get("product"), Slug: q.Get("slug"), Query: q.Get("q"), Version: q.Get("version")}
		if f.Version != "" && (f.Product == "" || !generation.MatchString(f.Version)) {
			w.WriteHeader(400)
			return
		}
		if (f.Locale != "ru" && f.Locale != "en") || len(f.Query) > 800 || len(f.Product) > 100 || len(f.Slug) > 100 {
			w.WriteHeader(400)
			return
		}
		docs, err := repo.List(r.Context(), f, false)
		if err != nil {
			failure(w, err)
			return
		}
		pages := make([]page, len(docs))
		for i, d := range docs {
			pages[i], err = render(r, d, f.Product != "" && f.Slug != "")
			if err != nil {
				failure(w, err)
				return
			}
		}
		respond(w, map[string]any{"documents": pages})
	})
	mux.HandleFunc("GET /api/v1/preview/content", preview.read)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Add("Vary", "Accept")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		mux.ServeHTTP(w, r)
	})
}

type page struct {
	microdocs.Document
	Markdown string `json:"markdown,omitempty"`
	HTML     string `json:"html"`
}

// Keep raw HTML and unsafe URI rendering disabled, including in previews.
var markdown = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough))

func render(r *http.Request, d microdocs.Document, full bool) (page, error) {
	p := page{Document: d}
	// Nitro renders MDC from the same revision as the legacy HTML response.
	if full && r.Header.Get("Accept") == "application/vnd.qubeek.docs+json" {
		p.Markdown = d.Markdown
		return p, nil
	}
	if full {
		var buf bytes.Buffer
		if err := markdown.Convert([]byte(d.Markdown), &buf); err != nil {
			return page{}, err
		}
		p.HTML = buf.String()
	}
	return p, nil
}

func failure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, microdocs.ErrNotFound):
		w.WriteHeader(404)
	case errors.Is(err, microdocs.ErrInvalid):
		w.WriteHeader(400)
	default:
		w.WriteHeader(503)
	}
}

func respond(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(data)
}
