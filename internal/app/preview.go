package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/qubeekio/micro-docs"
	"github.com/qubeekio/micro-docs/internal/transport"
)

// Micro 1.1 exposes preview through its HTTP distribution, not Runtime.
// Keep both listeners inside this process's network namespace.
type previewClient struct{ manage, public, editor, destination string }

var loopback = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (p previewClient) ready(ctx context.Context, stopped <-chan error) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return errors.New("app: preview startup timeout")
		case <-stopped:
			return errors.New("app: Micro preview failed to start")
		case <-tick.C:
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.manage+"/readyz", nil)
			if err != nil {
				return errors.New("app: invalid preview listener")
			}
			resp, err := loopback.Do(req)
			if err == nil {
				resp.Body.Close()
				if resp.StatusCode == 204 {
					return nil
				}
			}
		}
	}
}

func (p previewClient) issue(ctx context.Context, ref microdocs.Ref) (transport.PreviewLink, error) {
	var empty transport.PreviewLink
	id, err := strconv.ParseInt(ref.ID, 10, 64)
	if err != nil || id < 1 || strconv.FormatInt(id, 10) != ref.ID || ref.Revision < 1 {
		return empty, microdocs.ErrInvalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.manage+"/manage/documents/"+ref.ID+"/preview", nil)
	if err != nil {
		return empty, err
	}
	req.Header.Set("If-Match", strconv.Itoa(ref.Revision))
	req.Header.Set("Authorization", "Bearer "+p.editor)
	resp, err := loopback.Do(req)
	if err != nil {
		return empty, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 404:
		return empty, microdocs.ErrNotFound
	case 409, 412:
		return empty, microdocs.ErrConflict
	case 200:
	default:
		return empty, errors.New("app: preview unavailable")
	}
	var link transport.PreviewLink
	if json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&link) != nil || !strings.HasPrefix(link.URL, p.destination+"#preview=") || link.ExpiresAt == "" {
		return empty, errors.New("app: invalid preview response")
	}
	return link, nil
}

func (p previewClient) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.URL.RawQuery != "" {
		w.WriteHeader(400)
		return
	}
	if len(r.Header.Values("Authorization")) != 1 {
		w.WriteHeader(401)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, p.public+"/api/v1/preview/content", nil)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	req.Header.Set("Authorization", r.Header.Get("Authorization"))
	resp, err := loopback.Do(req)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 400, 401, 404, 429:
		w.WriteHeader(resp.StatusCode)
		return
	case 200:
	default:
		w.WriteHeader(503)
		return
	}
	// Render the verified public projection, never re-read the current draft.
	var snapshot struct {
		Collection string
		ID         int64
		Revision   int
		Data       struct{ Product, Slug, Title, Language, Body, Release string }
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&snapshot) != nil || snapshot.Collection != "documents" || snapshot.ID <= 0 || snapshot.Revision <= 0 {
		w.WriteHeader(404)
		return
	}
	d := snapshot.Data
	page, err := render(r, microdocs.Document{ID: strconv.FormatInt(snapshot.ID, 10), Revision: snapshot.Revision, Locale: d.Language, Product: d.Product, Slug: d.Slug, Title: d.Title, Markdown: d.Body, Release: d.Release}, true)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, map[string]any{"document": page})
}
