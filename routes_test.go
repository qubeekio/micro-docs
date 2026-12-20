package microdocs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qubeekio/micro/core"
)

func TestMountedRoutes(t *testing.T) {
	s := sqlite(t)()
	d := save(t, s, Document{Locale: "en", Product: "example", Slug: "start", Title: "Start", Markdown: "published body"})
	if err := s.Publish(t.Context(), []Ref{ref(d)}); err != nil {
		t.Fatal(err)
	}
	d.Markdown = "draft body"
	save(t, s, d)
	for _, tc := range []struct {
		name           string
		register       func(*core.Runtime, core.Routes) error
		admin, allowed bool
	}{
		{"default", mount, false, true},
		{"editor", mountForProducts([]string{"example"}, nil), false, true},
		{"admin", mountForProducts(nil, []string{"example"}), true, true},
		{"empty editor", mountForProducts([]string{}, []string{"example"}), false, false},
		{"nil admin", mountForProducts([]string{"example"}, nil), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			public, private := http.NewServeMux(), http.NewServeMux()
			routes := core.Routes{Public: public.Handle, MCP: private.Handle, IsAdmin: func(context.Context) bool { return tc.admin }}
			if err := tc.register(s.runtime, routes); err != nil {
				t.Fatal(err)
			}
			for path, want := range map[string]string{"/api/v1/docs?locale=en&product=example&slug=start": "published body", "/api/v1/docs/catalog?locale=en": `"versions":[]`} {
				w := httptest.NewRecorder()
				public.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
				if w.Code != 200 || !strings.Contains(w.Body.String(), want) || strings.Contains(w.Body.String(), "draft body") {
					t.Fatal(w.Code, w.Body.String())
				}
			}
			endpoint := func(m *http.ServeMux, path string) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.URL.Path = path; m.ServeHTTP(w, r) })
			}
			reader := connect(t, endpoint(public, "/mcp"))
			if got := call(t, reader, "list_pages", `{}`); !strings.Contains(got, "published body") || strings.Contains(got, "draft body") {
				t.Fatal(got)
			}
			editor := connect(t, endpoint(private, "/editor/mcp"))
			if got := call(t, editor, "list_pages", `{}`); strings.Contains(got, "draft body") != tc.allowed {
				t.Fatal(got)
			}
			if !tc.allowed {
				rejected(t, editor, "create_page", `{"product":"example","locale":"en","title":"Other","slug":"other","markdown":"content"}`, "not found")
			}
		})
	}
}
