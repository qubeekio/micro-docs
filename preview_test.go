package microdocs

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qubeekio/micro/core"
)

func TestMicroPreview(t *testing.T) {
	const target = "https://example.test/ru/docs-preview"
	routes := core.Routes{
		IssuePreview: func(_ context.Context, collection string, id, rev int64) (core.Data, error) {
			if collection != "documents" || id != 7 || rev != 2 {
				t.Fatal("wrong preview reference")
			}
			return core.Data{"url": target + "#preview=sample", "expires_at": "2027-01-01T10:00:00Z", "token": "private"}, nil
		},
		ReadPreview: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer sample" {
				w.WriteHeader(401)
				return
			}
			io.WriteString(w, `{"collection":"documents","id":7,"revision":2,"data":{"title":"Preview","body":"**Pinned**","private":"hidden"}}`)
		}),
	}
	issue := previewIssuer(routes)
	link, err := issue(t.Context(), Ref{ID: "7", Revision: 2})
	if err != nil || link.URL != target+"#preview=sample" {
		t.Fatal("link issue failed")
	}
	if _, err := issue(t.Context(), Ref{ID: "../7", Revision: 2}); err == nil {
		t.Fatal("invalid ID accepted")
	}
	h := testHandler(t, routes)
	for key, want := range map[string]int{"sample": 200, "other": 401} {
		req := httptest.NewRequest("GET", "/api/v1/docs/preview/content", nil)
		req.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		text := w.Body.String()
		if w.Code != want || strings.Contains(text, "hidden") || w.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
			t.Fatal("unexpected preview response")
		}
		if want == 200 && (!strings.Contains(text, `"revision":2`) || !strings.Contains(text, "Pinned") || strings.Contains(text, "**")) {
			t.Fatal("wrong projection")
		}
	}
}
