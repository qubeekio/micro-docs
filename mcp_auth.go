package microdocs

import (
	"context"
	"net/http"
	"slices"
)

const (
	docsRead        = "docs:read"
	docsWrite       = "docs:write"
	docsPublish     = "docs:publish"
	releasesWrite   = "releases:write"
	releasesPublish = "releases:publish"
	versionsManage  = "versions:manage"
)

type principal struct {
	products []string
	scopes   []string
}

func (p *principal) allows(product string) bool {
	return p == nil || p.products == nil || slices.Contains(p.products, product)
}

func (p *principal) has(scope string) bool {
	return p != nil && slices.Contains(p.scopes, scope)
}

type principalKey struct{}

func roleHandler(repo Repository, p *principal, issue issuePreview) http.Handler {
	h := server(repo, p, issue)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := r.Clone(context.WithValue(r.Context(), principalKey{}, p))
		req.Header.Del("Authorization")
		h.ServeHTTP(w, req)
	})
}

// Micro authenticates this listener before dispatch. Each role owns a separate
// stateless server so even tool discovery reflects the current request's grants.
func editorMCP(repo Repository, issue issuePreview, isAdmin func(context.Context) bool, editorProducts, adminProducts []string) http.Handler {
	editor := roleHandler(repo, &principal{products: editorProducts, scopes: []string{docsRead, docsWrite, releasesWrite}}, issue)
	admin := roleHandler(repo, &principal{products: adminProducts, scopes: []string{docsRead, docsWrite, releasesWrite, docsPublish, releasesPublish, versionsManage}}, issue)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isAdmin(r.Context()) {
			admin.ServeHTTP(w, r)
			return
		}
		editor.ServeHTTP(w, r)
	})
}
