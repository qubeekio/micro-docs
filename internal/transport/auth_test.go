package transport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qubeekio/micro-docs"
)

const testBearer = "unit-test-credential-never-used-outside-tests"
const allScopes = `["docs:read","docs:write","docs:publish","releases:write","releases:publish","versions:manage"]`

func configFor(products, scopes string) string {
	return fmt.Sprintf(`[{"token":%q,"products":%s,"scopes":%s}]`, testBearer, products, scopes)
}
func authenticated(t *testing.T, repo microdocs.Repository, issue IssuePreview, products, scopes string) http.Handler {
	t.Helper()
	h, err := AuthenticatedMCP(repo, issue, configFor(products, scopes))
	if err != nil {
		t.Fatal(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+testBearer)
		h.ServeHTTP(w, r)
	})
}

func TestCredentialBoundary(t *testing.T) {
	valid := configFor(`["example"]`, `["docs:read"]`)
	for i, cfg := range []string{
		"", "null", "[]", "[{}]", valid + "[]", valid[:len(valid)-1] + "," + valid[1:],
		strings.Replace(valid, testBearer, "short", 1), strings.Replace(valid, "example", "*", 1),
		strings.Replace(valid, `"scopes":`, `"scopes":[],"scopes":`, 1),
		strings.Replace(valid, `"scopes":`, `"scope":[],"scopes":`, 1),
		configFor(`[]`, allScopes), configFor(`["example"]`, `["docs:write"]`), configFor(`["example"]`, `["docs:read","*"]`),
	} {
		if h, err := AuthenticatedMCP(&fixture{}, nil, cfg); err == nil || h != nil {
			t.Errorf("invalid config %d accepted", i)
		}
	}
	h, err := AuthenticatedMCP(&fixture{}, nil, valid)
	if err != nil {
		t.Fatal(err)
	}
	for _, hdr := range [][]string{nil, {"Bearer invalid"}, {"Basic " + testBearer}, {"Bearer " + testBearer, "Bearer invalid"}} {
		r := httptest.NewRequest("POST", "/editor/mcp?token="+testBearer, nil)
		r.Header["Authorization"] = hdr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 401 || w.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("expected bearer challenge, got %d", w.Code)
		}
	}
	w := httptest.NewRecorder()
	MCP(&fixture{}, true).ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != 404 {
		t.Fatal("unauthenticated editor enabled")
	}
}

func TestIndependentPrincipals(t *testing.T) {
	reader := configFor(`["example"]`, `["docs:read"]`)
	writer := strings.Replace(configFor(`["private"]`, allScopes), testBearer, testBearer+"2", 1)
	h, err := AuthenticatedMCP(&fixture{current: published()}, nil, reader[:len(reader)-1]+","+writer[1:])
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "2", ""} {
		cs := connect(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+testBearer+suffix)
			h.ServeHTTP(w, r)
		}))
		got := call(t, cs, "list_products", `{}`)
		if suffix == "" {
			if got != `{"products":["example"]}` {
				t.Fatal(got)
			}
			rejected(t, cs, "page_history", `{"id":"a"}`, "")
		} else {
			if got != `{"products":["private"]}` {
				t.Fatal(got)
			}
			rejected(t, cs, "read_page", `{"id":"a"}`, "not found")
		}
	}
}

func TestProductBoundaries(t *testing.T) {
	d := published()
	d.Revision = 2
	d.RelatedIDs = []string{"b"}
	f := &fixture{current: d}
	issued := false
	issue := func(context.Context, microdocs.Ref) (PreviewLink, error) {
		issued = true
		return PreviewLink{URL: "private"}, nil
	}
	cs := connect(t, authenticated(t, f, issue, `["example"]`, allScopes))
	for name, args := range map[string]string{"list_products": `{}`, "list_pages": `{}`, "page_links": `{"id":"a"}`, "page_history": `{"id":"a"}`, "read_page": `{"id":"a"}`, "search_pages": `{"query":"Intro","locale":"en","product":"example"}`} {
		got := call(t, cs, name, args)
		if strings.Contains(got, `"b"`) || strings.Contains(got, `"private"`) {
			t.Errorf("%s leaked outside product: %s", name, got)
		}
	}
	fields := `"product":"example","locale":"en","title":"Intro","markdown":"new","slug":"intro"`
	for _, tc := range []struct{ name, args string }{
		{"list_pages", `{"product":"private"}`}, {"search_pages", `{"query":"test","product":"private"}`},
		{"read_page", `{"id":"b"}`}, {"page_links", `{"id":"b"}`}, {"page_history", `{"id":"b"}`},
		{"content_preview", `{"id":"b","revision":2}`}, {"content_preview", `{"id":"a","revision":2}`},
		{"create_page", `{` + fields + `,"parentId":"b"}`}, {"create_page", `{` + fields + `,"relatedIds":["b"]}`},
		{"create_page", `{` + strings.Replace(fields, "example", "private", 1) + `}`},
		{"update_page", `{"id":"b","revision":2,` + fields + `,"release":"v2"}`},
		{"update_page", `{"id":"a","revision":2,` + fields + `,"relatedIds":["b"]}`},
		{"move_page", `{"id":"a","revision":2,"parentId":"b"}`}, {"move_page", `{"id":"b","revision":2,"parentId":""}`},
		{"rollback_page", `{"id":"b","revision":2,"targetRevision":1}`}, {"rollback_page", `{"id":"a","revision":2,"targetRevision":2}`},
		{"publish_pages", `{"refs":[{"id":"a","revision":2}]}`},
	} {
		rejected(t, cs, tc.name, tc.args, "not found")
	}
	rejected(t, cs, "update_page", `{"id":"a","revision":2,`+strings.Replace(fields, "example", "private", 1)+`}`, "invalid document")
	if issued || f.current.Revision != 2 || f.publications != 0 {
		t.Fatal("denied call had side effects")
	}
	f.current.RelatedIDs = nil
	for _, name := range []string{"validate_pages", "publish_pages"} {
		rejected(t, cs, name, `{"refs":[{"id":"a","revision":2},{"id":"b","revision":2}]}`, "not found")
	}
	if f.publications != 0 {
		t.Fatal("mixed publication reached repository")
	}
	rejected(t, cs, "content_preview", `{"id":"a","revision":1}`, "conflict")
	if issued {
		t.Fatal("stale preview issued")
	}
	call(t, cs, "content_preview", `{"id":"a","revision":2}`)
	if !issued {
		t.Fatal("no preview issued")
	}
	if got := call(t, cs, "create_page", `{`+fields+`,"order":17}`); !strings.Contains(got, `"order":17`) {
		t.Fatal(got)
	}
}
