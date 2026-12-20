package microdocs

import (
	"slices"

	"github.com/qubeekio/micro/core"
)

func mount(rt *core.Runtime, routes core.Routes) error {
	return registerRoutes(Bind(rt), routes, nil, nil)
}

func mountForProducts(editorProducts, adminProducts []string) func(*core.Runtime, core.Routes) error {
	// Only mount uses nil to mean unrestricted. An omitted allowlist here denies all.
	editors := append([]string{}, editorProducts...)
	admins := append([]string{}, adminProducts...)
	return func(rt *core.Runtime, routes core.Routes) error {
		for _, products := range [][]string{editors, admins} {
			for i, p := range products {
				if !validProduct(p) || slices.Contains(products[:i], p) {
					return ErrInvalid
				}
			}
		}
		return registerRoutes(Bind(rt), routes, editors, admins)
	}
}

func registerRoutes(repo Repository, routes core.Routes, editors, admins []string) error {
	if routes.IsAdmin == nil || routes.MCP == nil || routes.Public == nil {
		return ErrInvalid
	}
	registerHTTP(repo, routes)
	routes.Public("POST /mcp", docsHeaders(server(repo, nil, nil)))
	var issue issuePreview
	if routes.IssuePreview != nil && routes.ReadPreview != nil {
		issue = previewIssuer(routes)
		routes.Public("GET /api/v1/docs/preview/content", docsHeaders(previewReader(routes.ReadPreview)))
	}
	routes.MCP("/editor/mcp", docsHeaders(editorMCP(repo, issue, routes.IsAdmin, editors, admins)))
	return nil
}
