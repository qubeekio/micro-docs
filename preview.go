package microdocs

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/qubeekio/micro/core"
)

func previewIssuer(routes core.Routes) issuePreview {
	return func(ctx context.Context, ref Ref) (previewLink, error) {
		id, err := parseID(ref.ID)
		if err != nil || ref.Revision < 1 {
			return previewLink{}, ErrInvalid
		}
		data, err := routes.IssuePreview(ctx, documents, id, int64(ref.Revision))
		if err != nil {
			return previewLink{}, storeError("issue preview", err)
		}
		url, _ := data["url"].(string)
		expires, _ := data["expires_at"].(string)
		if !strings.Contains(url, "#preview=") || expires == "" {
			return previewLink{}, ErrInvalid
		}
		return previewLink{URL: url, ExpiresAt: expires}, nil
	}
}

// Capture the host's verified projection in memory. Forward neither raw data
// nor arbitrary error bodies, and never fetch a newer draft to render a link.
type previewResponse struct {
	bytes.Buffer
	header http.Header
	status int
}

func (p *previewResponse) Header() http.Header    { return p.header }
func (p *previewResponse) WriteHeader(status int) { p.status = status }

func previewReader(read http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Referrer-Policy", "no-referrer")
		resp := &previewResponse{header: make(http.Header), status: http.StatusOK}
		read.ServeHTTP(resp, r)
		switch resp.status {
		case 400, 401, 404, 429:
			if resp.status == 401 {
				w.Header().Set("WWW-Authenticate", "Bearer")
			}
			w.WriteHeader(resp.status)
			return
		case 200:
		default:
			w.WriteHeader(503)
			return
		}
		var snapshot struct {
			Collection string
			ID         int64
			Revision   int
			Data       struct{ Product, Slug, Title, Language, Body, Release string }
		}
		if json.Unmarshal(resp.Bytes(), &snapshot) != nil || snapshot.Collection != documents || snapshot.ID <= 0 || snapshot.Revision <= 0 {
			w.WriteHeader(404)
			return
		}
		d := snapshot.Data
		page, err := render(r, Document{ID: key(snapshot.ID), Revision: snapshot.Revision, Locale: d.Language, Product: d.Product, Slug: d.Slug, Title: d.Title, Markdown: d.Body, Release: d.Release}, true)
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, map[string]any{"document": page})
	}
}
