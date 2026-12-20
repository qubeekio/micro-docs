package transport

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qubeekio/micro-docs"
)

// MCP only serves published content. Legacy editor requests must fail closed.
func MCP(repo microdocs.Repository, editor bool) http.Handler {
	if editor {
		return http.NotFoundHandler()
	}
	return server(repo, nil, nil)
}

type PreviewLink struct {
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"`
}
type IssuePreview func(context.Context, microdocs.Ref) (PreviewLink, error)

type api struct {
	server  *mcp.Server
	user    *principal
	repo    microdocs.Repository
	catalog microdocs.Catalog
	drafts  bool
}

func server(repo microdocs.Repository, user *principal, issue IssuePreview) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "microdocs", Version: "1.0.0"}, nil)
	catalog, _ := repo.(microdocs.Catalog)
	a := api{s, user, repo, catalog, user.has(docsWrite) || user.has(docsPublish)}
	a.registerReads()
	if guides, ok := repo.(microdocs.GuideStore); ok {
		a.registerGuides(guides)
	}
	if catalog != nil {
		a.registerCatalog()
	}
	if user != nil {
		a.registerEditor(issue)
	}
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}

func tool[I, O any](a api, scope, name, description string, readOnly bool, run func(context.Context, I) (O, error)) {
	if scope != docsRead && !a.user.has(scope) {
		return
	}
	definition := &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly}}
	mcp.AddTool(a.server, definition, func(ctx context.Context, _ *mcp.CallToolRequest, in I) (*mcp.CallToolResult, O, error) {
		var zero O
		if a.user != nil && (ctx.Value(principalKey{}) != a.user || !a.user.has(docsRead) || !a.user.has(scope)) {
			return nil, zero, fmt.Errorf("%s: unauthorized", name)
		}
		out, err := run(ctx, in)
		if err != nil {
			// SDK tool errors are visible to clients, including unauthenticated readers.
			for _, safe := range []error{microdocs.ErrNotFound, microdocs.ErrConflict, microdocs.ErrInvalid} {
				if errors.Is(err, safe) {
					return nil, zero, fmt.Errorf("%s: %w", name, safe)
				}
			}
			return nil, zero, fmt.Errorf("%s: repository unavailable", name)
		}
		return nil, out, nil
	})
}

type pageID struct {
	ID string `json:"id"`
}
type versionedPage struct {
	ID      string `json:"id"`
	Version string `json:"version,omitempty"`
}
type productFilter struct {
	Locale string `json:"locale,omitempty"`
}
type pageFilter struct {
	Product string `json:"product,omitempty"`
	Locale  string `json:"locale,omitempty"`
	Slug    string `json:"slug,omitempty"`
	Version string `json:"version,omitempty"`
}
type searchFilter struct {
	Query   string `json:"query"`
	Product string `json:"product,omitempty"`
	Locale  string `json:"locale,omitempty"`
	Version string `json:"version,omitempty"`
}
type products struct {
	Products []string `json:"products"`
}
type pages struct {
	Pages []microdocs.Document `json:"pages"`
}
type links struct {
	ParentID   string   `json:"parentId,omitempty"`
	Children   []string `json:"children"`
	RelatedIDs []string `json:"relatedIds"`
	Backlinks  []string `json:"backlinks"`
}

func (a api) get(ctx context.Context, id, version string, drafts bool) (microdocs.Document, error) {
	var d microdocs.Document
	var err error
	if strings.TrimSpace(id) == "" {
		return d, microdocs.ErrInvalid
	}
	if version != "" {
		if a.catalog == nil {
			return d, microdocs.ErrInvalid
		}
		d, err = a.catalog.GetVersion(ctx, id, version)
	} else {
		d, err = a.repo.Get(ctx, id, drafts)
	}
	if err != nil {
		return microdocs.Document{}, err
	}
	if d.ID != id || !a.user.allows(d.Product) {
		return microdocs.Document{}, microdocs.ErrNotFound
	}
	return d, nil
}

// A filtered result can still reference pages outside its own product or version.
func (a api) visibleLinks(ctx context.Context, d microdocs.Document, version string, known map[string]bool) microdocs.Document {
	if a.user == nil && version == "" {
		return d
	}
	hidden := func(id string) bool {
		if visible, ok := known[id]; ok {
			return !visible
		}
		_, err := a.get(ctx, id, version, a.drafts)
		if known != nil {
			known[id] = err == nil
		}
		return err != nil
	}
	if d.ParentID != "" && hidden(d.ParentID) {
		d.ParentID = ""
	}
	d.RelatedIDs = slices.DeleteFunc(slices.Clone(d.RelatedIDs), hidden)
	return d
}

func (a api) list(ctx context.Context, f microdocs.Filter) ([]microdocs.Document, error) {
	if f.Product != "" && !a.user.allows(f.Product) {
		return nil, microdocs.ErrNotFound
	}
	docs, err := a.repo.List(ctx, f, a.drafts && f.Version == "")
	if err != nil {
		return nil, err
	}
	out := make([]microdocs.Document, 0, len(docs))
	for _, d := range docs {
		if a.user.allows(d.Product) && (f.Product == "" || f.Product == d.Product) {
			out = append(out, d)
		}
	}
	return out, nil
}

func (a api) pages(ctx context.Context, f microdocs.Filter) (pages, error) {
	docs, err := a.list(ctx, f)
	if err != nil || a.user == nil && f.Version == "" {
		return pages{docs}, err
	}
	known := make(map[string]bool, len(docs))
	for _, d := range docs {
		known[d.ID] = true
	}
	for i, d := range docs {
		docs[i] = a.visibleLinks(ctx, d, f.Version, known)
	}
	return pages{docs}, nil
}

func (a api) registerReads() {
	view := "published pages"
	if a.drafts {
		view = "current drafts (explicit versions always read published pages)"
	}
	tool(a, docsRead, "list_products", "List distinct products with "+view+" in the requested locale.", true, func(ctx context.Context, in productFilter) (products, error) {
		docs, err := a.list(ctx, microdocs.Filter{Locale: in.Locale})
		names := make([]string, len(docs))
		for i, d := range docs {
			names[i] = d.Product
		}
		slices.Sort(names)
		return products{slices.Compact(names)}, err
	})
	tool(a, docsRead, "list_pages", "List "+view+" filtered by product, locale, slug or version.", true, func(ctx context.Context, in pageFilter) (pages, error) {
		return a.pages(ctx, microdocs.Filter{Locale: in.Locale, Product: in.Product, Slug: in.Slug, Version: in.Version})
	})
	tool(a, docsRead, "read_page", "Read a document by ID from "+view+".", true, func(ctx context.Context, in versionedPage) (microdocs.Document, error) {
		d, err := a.get(ctx, in.ID, in.Version, a.drafts)
		return a.visibleLinks(ctx, d, in.Version, nil), err
	})
	tool(a, docsRead, "search_pages", "Search "+view+" by text, optionally restricting product, locale and version.", true, func(ctx context.Context, in searchFilter) (pages, error) {
		if strings.TrimSpace(in.Query) == "" {
			return pages{}, microdocs.ErrInvalid
		}
		return a.pages(ctx, microdocs.Filter{Locale: in.Locale, Product: in.Product, Query: in.Query, Version: in.Version})
	})
	tool(a, docsRead, "page_links", "Find parent, children, related pages and backlinks within "+view+".", true, func(ctx context.Context, in versionedPage) (links, error) {
		filter := microdocs.Filter{Version: in.Version}
		if in.Version != "" {
			d, err := a.get(ctx, in.ID, in.Version, false)
			if err != nil {
				return links{}, err
			}
			filter.Product = d.Product
		}
		docs, err := a.list(ctx, filter)
		if err != nil {
			return links{}, err
		}
		i := slices.IndexFunc(docs, func(d microdocs.Document) bool { return d.ID == in.ID })
		if i < 0 {
			return links{}, microdocs.ErrNotFound
		}
		page := docs[i]
		out := links{Children: []string{}, RelatedIDs: []string{}, Backlinks: []string{}}
		for _, d := range docs {
			if page.ParentID == d.ID {
				out.ParentID = d.ID
			}
			if d.ParentID == page.ID {
				out.Children = append(out.Children, d.ID)
			}
			if slices.Contains(page.RelatedIDs, d.ID) {
				out.RelatedIDs = append(out.RelatedIDs, d.ID)
			}
			if slices.Contains(d.RelatedIDs, page.ID) {
				out.Backlinks = append(out.Backlinks, d.ID)
			}
		}
		return out, nil
	})
}
