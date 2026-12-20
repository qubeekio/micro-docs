package transport

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qubeekio/micro-docs"
)

type fixture struct {
	current      microdocs.Document
	publications int
}

func published() microdocs.Document {
	return microdocs.Document{ID: "a", Product: "example", Locale: "en", Slug: "intro", Title: "Intro", Markdown: "public", Revision: 1, Release: "v1"}
}

func (f *fixture) List(_ context.Context, filter microdocs.Filter, drafts bool) ([]microdocs.Document, error) {
	a := published()
	if drafts {
		a = f.current
	}
	if filter.Query != "" && filter != (microdocs.Filter{Product: "example", Locale: "en", Query: "Intro"}) {
		return nil, microdocs.ErrInvalid
	}
	result := []microdocs.Document{a}
	if drafts {
		result = append(result, microdocs.Document{ID: "b", Product: "private", RelatedIDs: []string{"a"}, Revision: 2})
	}
	return result, nil
}

func (f *fixture) Get(_ context.Context, id string, drafts bool) (microdocs.Document, error) {
	if drafts && id == "b" {
		return microdocs.Document{ID: "b", Product: "private", RelatedIDs: []string{"a"}, Revision: 2}, nil
	}
	if drafts && id == "c" {
		return microdocs.Document{ID: "c", Product: "example", Locale: "en", Revision: 1}, nil
	}
	if id == "broken" {
		return microdocs.Document{}, errors.New("internal storage detail")
	}
	if id != "a" {
		return microdocs.Document{}, microdocs.ErrNotFound
	}
	if drafts {
		return f.current, nil
	}
	return published(), nil
}

func (f *fixture) Save(_ context.Context, d microdocs.Document) (microdocs.Document, error) {
	if d.ID == "" && d.Revision == 0 {
		d.ID = "new"
		d.Revision = 1
		return d, nil
	}
	if d.ID != "a" || d.Revision != f.current.Revision {
		return microdocs.Document{}, microdocs.ErrConflict
	}
	d.Revision++
	f.current = d
	return d, nil
}

func (f *fixture) History(_ context.Context, id string) ([]microdocs.Document, error) {
	if id != "a" {
		return nil, microdocs.ErrNotFound
	}
	return []microdocs.Document{published(), f.current}, nil
}

func (f *fixture) Validate(_ context.Context, refs []microdocs.Ref) error {
	if !slices.Equal(refs, []microdocs.Ref{{ID: "a", Revision: f.current.Revision}, {ID: "b", Revision: 2}}) {
		return microdocs.ErrConflict
	}
	return nil
}

func (f *fixture) Publish(ctx context.Context, refs []microdocs.Ref) error {
	if err := f.Validate(ctx, refs); err != nil {
		return err
	}
	f.publications++
	return nil
}

func session(t *testing.T, editor bool, expectedPublications int) *mcp.ClientSession {
	t.Helper()
	d := published()
	d.Revision, d.Markdown, d.RelatedIDs = 2, "draft", []string{"b"}
	f := &fixture{current: d}
	t.Cleanup(func() {
		if f.publications != expectedPublications {
			t.Errorf("got %d successful publications, want %d", f.publications, expectedPublications)
		}
	})
	h := MCP(f, false)
	if editor {
		h = authenticated(t, f, nil, `["example","private"]`, `["docs:read","docs:write","docs:publish"]`)
	}
	return connect(t, h)
}

func connect(t *testing.T, h http.Handler) *mcp.ClientSession {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: srv.URL, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name, args string) string {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
	if err != nil {
		t.Fatal(name, err)
	}
	if res.IsError || res.StructuredContent == nil {
		t.Fatalf("%s: %v", name, res.Content)
	}
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func rejected(t *testing.T, cs *mcp.ClientSession, name, args, expected string) {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
	if err != nil && expected == "" {
		return
	}
	if err != nil || !res.IsError || len(res.Content) != 1 || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, expected) {
		t.Fatalf("%s: got %+v, %v; want error %q", name, res, err, expected)
	}
}

func TestVisibility(t *testing.T) {
	for _, editor := range []bool{false, true} {
		cs := session(t, editor, 0)
		list, err := cs.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"list_products", "list_pages", "read_page", "search_pages", "page_links"}
		if editor {
			want = append(want, "create_page", "update_page", "move_page", "validate_pages", "page_history", "rollback_page", "publish_pages")
		}
		var names []string
		for _, tool := range list.Tools {
			names = append(names, tool.Name)
		}
		slices.Sort(names)
		slices.Sort(want)
		if !slices.Equal(names, want) {
			t.Fatalf("editor=%v: got %v, want %v", editor, names, want)
		}
		for _, tc := range []struct{ name, args, live, draft string }{
			{"list_products", `{}`, `"example"`, `"private"`},
			{"list_pages", `{}`, `"public"`, `"draft"`},
			{"read_page", `{"id":"a"}`, `"public"`, `"draft"`},
			{"search_pages", `{"query":"Intro","locale":"en","product":"example"}`, `"public"`, `"draft"`},
			{"page_links", `{"id":"a"}`, `"children":[]`, `"b"`},
		} {
			got := call(t, cs, tc.name, tc.args)
			if strings.Contains(got, tc.draft) != editor || (!editor && !strings.Contains(got, tc.live)) {
				t.Errorf("editor=%v %s: %s", editor, tc.name, got)
			}
		}
		if !editor {
			rejected(t, cs, "read_page", `{"id":"a","drafts":true}`, "")
			rejected(t, cs, "page_links", `{"id":"b"}`, "not found")
			rejected(t, cs, "page_history", `{"id":"a"}`, "")
			rejected(t, cs, "publish_pages", `{"refs":[{"id":"a","revision":2},{"id":"b","revision":2}]}`, "")
			rejected(t, cs, "read_page", `{"id":"broken"}`, "repository unavailable")
		}
	}
}

func TestEditor(t *testing.T) {
	cs := session(t, true, 1)
	fields := `"product":"example","locale":"en","slug":"intro","title":"Intro","markdown":"edited"`
	for _, tc := range []struct{ name, args, want string }{
		{"create_page", `{` + fields + `,"release":"v2"}`, `"release":"v2"`},
		{"update_page", `{"id":"a","revision":2,` + fields + `}`, `"release":"v1"`},
		{"move_page", `{"id":"a","revision":3,"parentId":"c"}`, `"parentId":"c"`},
		{"page_history", `{"id":"a"}`, `"edited"`},
		{"rollback_page", `{"id":"a","revision":4,"targetRevision":1}`, `"public"`},
		{"validate_pages", `{"refs":[{"id":"a","revision":5},{"id":"b","revision":2}]}`, `"refs"`},
		{"publish_pages", `{"refs":[{"id":"a","revision":5},{"id":"b","revision":2}]}`, `"refs"`},
	} {
		if got := call(t, cs, tc.name, tc.args); !strings.Contains(got, tc.want) {
			t.Fatalf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
	rejected(t, cs, "move_page", `{"id":"a","revision":2,"parentId":""}`, "conflict")
	rejected(t, cs, "rollback_page", `{"id":"a","revision":3,"targetRevision":1}`, "conflict")
	rejected(t, cs, "publish_pages", `{"refs":[{"id":"a","revision":4},{"id":"b","revision":2}]}`, "conflict")
	rejected(t, cs, "publish_pages", `{"refs":[{"id":"a","revision":5},{"id":"a","revision":5}]}`, "invalid document")
}
