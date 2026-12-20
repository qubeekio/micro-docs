package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qubeekio/micro-docs"
)

func TestMicroPreview(t *testing.T) {
	const target = "https://example.test/ru/docs-preview"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /manage/documents/7/preview":
			if r.Header.Get("Authorization") != "Bearer internal" || r.Header.Get("If-Match") != "2" {
				t.Error("invalid issue request")
				w.WriteHeader(401)
				return
			}
			io.WriteString(w, `{"url":"https://example.test/ru/docs-preview#preview=sample","expires_at":"2027-01-01T10:00:00Z"}`)
		case "GET /api/v1/preview/content":
			if r.Header.Get("Authorization") != "Bearer sample" {
				w.WriteHeader(401)
				return
			}
			io.WriteString(w, `{"collection":"documents","id":7,"revision":2,"data":{"title":"Preview","body":"**Pinned**","private":"hidden"}}`)
		default:
			t.Error("unexpected Micro request")
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	p := previewClient{manage: upstream.URL, public: upstream.URL, editor: "internal", destination: target}
	link, err := p.issue(t.Context(), microdocs.Ref{ID: "7", Revision: 2})
	if err != nil || link.URL != target+"#preview=sample" {
		t.Fatal("link issue failed")
	}
	if _, err := p.issue(t.Context(), microdocs.Ref{ID: "../7", Revision: 2}); err == nil {
		t.Fatal("invalid ID accepted")
	}
	h := testHandler(t, p)
	for key, want := range map[string]int{"sample": 200, "other": 401} {
		req := httptest.NewRequest("GET", "/api/v1/preview/content", nil)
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
