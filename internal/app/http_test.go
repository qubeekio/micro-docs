package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qubeekio/micro-docs"
	"github.com/qubeekio/micro-docs/internal/transport"
)

type testRepo struct{ microdocs.Repository }

func (testRepo) List(_ context.Context, f microdocs.Filter, drafts bool) ([]microdocs.Document, error) {
	if drafts {
		panic("public endpoint requested drafts")
	}
	if f.Slug != "intro" {
		return nil, nil
	}
	return []microdocs.Document{{ID: "1", Markdown: "**Public**\n\n<script>alert(1)</script>\n\n[link](javascript:alert)"}}, nil
}
func (testRepo) Get(_ context.Context, id string, drafts bool) (microdocs.Document, error) {
	if id != "1" || !drafts {
		return microdocs.Document{}, microdocs.ErrNotFound
	}
	return microdocs.Document{ID: id, Markdown: "**Draft**"}, nil
}

func testHandler(t *testing.T, p previewClient) http.Handler {
	t.Helper()
	editor, err := transport.AuthenticatedMCP(testRepo{}, p.issue, `[{"token":"`+strings.Repeat("a", 32)+`","products":["frame"],"scopes":["docs:read"]}]`)
	if err != nil {
		t.Fatal(err)
	}
	return handler(testRepo{}, editor, p)
}

func TestDocsBoundary(t *testing.T) {
	token := strings.Repeat("a", 32)
	h := testHandler(t, previewClient{})
	for _, tc := range []struct {
		path, key string
		status    int
		want      string
	}{
		{"/editor/mcp", "", 401, ""},
		{"/editor/mcp", "wrong", 401, ""},
		{"/api/v1/docs/preview", token, 404, ""},
		{"/api/v1/preview/content", "", 401, ""},
		{"/api/v1/preview/content?token=test", "", 400, ""},
		{"/api/v1/docs?locale=en&drafts=true", token, 200, `"documents":[]`},
		{"/api/v1/docs?locale=ru&product=frame&slug=intro", "", 200, "Public"},
		{"/api/v1/docs", "", 400, ""},
	} {
		method := http.MethodPost
		if strings.HasPrefix(tc.path, "/api/v1/preview/") || strings.HasPrefix(tc.path, "/api/v1/docs?") || tc.path == "/api/v1/docs" {
			method = http.MethodGet
		}
		r := httptest.NewRequest(method, tc.path, strings.NewReader(`{"id":"1"}`))
		if tc.key != "" {
			r.Header.Set("Authorization", "Bearer "+tc.key)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		body := w.Body.String()
		if w.Code != tc.status || !strings.Contains(body, tc.want) || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %s", tc.path, w.Code, body)
		}
		for _, unsafe := range []string{"javascript:", "script>", "alert(1)", `"markdown"`} {
			if strings.Contains(body, unsafe) {
				t.Fatal("unsafe response", body)
			}
		}
	}
}

func TestMDCNegotiation(t *testing.T) {
	h := testHandler(t, previewClient{})
	for _, product := range []string{"", "frame"} {
		r := httptest.NewRequest("GET", "/api/v1/docs?locale=ru&slug=intro&product="+product, nil)
		r.Header.Set("Accept", "application/vnd.qubeek.docs+json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || strings.Contains(w.Body.String(), "**Public**") != (product != "") {
			t.Fatal("wrong source visibility", w.Body.String())
		}
	}
}
