package microdocs

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const allScopes = `["docs:read","docs:write","docs:publish","releases:write","releases:publish","versions:manage"]`

func authenticated(t *testing.T, repo Repository, issue issuePreview, products, scopes string) http.Handler {
	t.Helper()
	p := new(principal)
	if json.Unmarshal([]byte(products), &p.products) != nil || json.Unmarshal([]byte(scopes), &p.scopes) != nil {
		t.Fatal("invalid test role")
	}
	return roleHandler(repo, p, issue)
}

func TestIndependentPrincipals(t *testing.T) {
	f := &catalogFixture{}
	f.current = published()
	type adminKey struct{}
	h := editorMCP(f, nil, func(ctx context.Context) bool { return ctx.Value(adminKey{}) == true }, []string{"example"}, []string{"private"})
	for _, admin := range []bool{false, true, false} {
		cs := connect(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), adminKey{}, admin)))
		}))
		tools, err := cs.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tool := range tools.Tools {
			names = append(names, tool.Name)
		}
		for _, name := range []string{"publish_pages", "retire_pages", "publish_release", "create_version"} {
			if slices.Contains(names, name) != admin {
				t.Errorf("admin=%v: %s", admin, name)
			}
		}
		if !slices.Contains(names, "create_page") || !slices.Contains(names, "save_release") || slices.Contains(names, "content_preview") {
			t.Fatal(names)
		}
		got := call(t, cs, "list_products", `{}`)
		if admin {
			if got != `{"products":["private"]}` {
				t.Fatal(got)
			}
			rejected(t, cs, "read_page", `{"id":"a"}`, "not found")
		} else if got != `{"products":["example"]}` {
			t.Fatal(got)
		}
	}
}

func TestProductBoundaries(t *testing.T) {
	d := published()
	d.Revision = 2
	d.RelatedIDs = []string{"b"}
	f := &fixture{current: d}
	issued := false
	issue := func(context.Context, Ref) (previewLink, error) {
		issued = true
		return previewLink{URL: "private"}, nil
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
