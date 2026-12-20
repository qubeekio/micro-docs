package transport

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/qubeekio/micro-docs"
)

type catalogFixture struct {
	fixture
	writes []string
}

func (f *catalogFixture) Versions(context.Context, string) ([]microdocs.Version, error) {
	return []microdocs.Version{{Product: "example", Version: "1.0"}, {Product: "private", Version: "1.0"}}, nil
}
func (f *catalogFixture) CreateVersion(_ context.Context, p, v string) (microdocs.Version, error) {
	f.writes = append(f.writes, "version")
	return microdocs.Version{Product: p, Version: v, Current: true}, nil
}
func (f *catalogFixture) GetVersion(_ context.Context, id, version string) (microdocs.Document, error) {
	if version != "1.0" {
		return microdocs.Document{}, microdocs.ErrNotFound
	}
	d := published()
	d.Markdown = "archived"
	if id == "b" {
		d.ID = "b"
		d.Product = "private"
	}
	return d, nil
}
func (f *catalogFixture) List(ctx context.Context, filter microdocs.Filter, drafts bool) ([]microdocs.Document, error) {
	if filter.Version == "" {
		return f.fixture.List(ctx, filter, drafts)
	}
	if filter.Product != "example" || drafts || filter.Version != "1.0" {
		return nil, microdocs.ErrInvalid
	}
	d, _ := f.GetVersion(ctx, "a", filter.Version)
	return []microdocs.Document{d, {ID: "c", Product: "example", ParentID: "a"}}, nil
}
func (f *catalogFixture) Releases(_ context.Context, _, _ string, drafts bool) ([]microdocs.Release, error) {
	title := "published notes"
	if drafts {
		title = "draft notes"
	}
	return []microdocs.Release{
		{ID: "1", Product: "example", Locale: "en", Revision: 2, Title: title, Version: "1.10.0", Migration: "upgrade", Changes: []microdocs.Change{{Kind: "breaking", Text: "renamed"}, {Kind: "added", Text: "new"}}},
		{ID: "2", Product: "private", Locale: "en", Revision: 2, Version: "1.10.0", Changes: []microdocs.Change{}},
		{ID: "3", Product: "example", Locale: "en", Revision: 1, Version: "1.9.0", Changes: []microdocs.Change{{Kind: "fixed", Text: "bug"}}},
	}, nil
}
func (f *catalogFixture) SaveRelease(_ context.Context, r microdocs.Release) (microdocs.Release, error) {
	f.writes = append(f.writes, "release")
	return r, nil
}
func (f *catalogFixture) PublishRelease(context.Context, string, microdocs.Ref) error {
	f.writes = append(f.writes, "publish")
	return nil
}
func (f *catalogFixture) Retire(context.Context, string, []microdocs.Ref) error {
	f.writes = append(f.writes, "retire")
	return nil
}

type componentFixture struct{ catalogFixture }

func (f *componentFixture) Releases(context.Context, string, string, bool) ([]microdocs.Release, error) {
	r := microdocs.Release{Product: "frame", Component: "ui", Locale: "ru", Version: "0.5.2", Changes: []microdocs.Change{}}
	php := r
	php.Component = "php"
	return []microdocs.Release{r, php}, nil
}

func TestComponentFilter(t *testing.T) {
	cs := connect(t, MCP(&componentFixture{}, false))
	for _, name := range []string{"get_changelog", "get_changes_between"} {
		args := `{"product":"frame","locale":"ru","component":"php","version":"0.5.2"}`
		if name == "get_changes_between" {
			args = `{"product":"frame","locale":"ru","component":"php","from":"0.5.1","to":"0.5.2"}`
		}
		got := call(t, cs, name, args)
		if !strings.Contains(got, `"component":"php"`) || strings.Contains(got, `"component":"ui"`) {
			t.Fatal(got)
		}
	}
}

func TestToolScopes(t *testing.T) {
	f := &catalogFixture{}
	f.current = published()
	f.current.Markdown = "draft"
	issue := func(context.Context, microdocs.Ref) (PreviewLink, error) { return PreviewLink{}, nil }
	restricted := map[string]string{"create_page": docsWrite, "update_page": docsWrite, "move_page": docsWrite, "rollback_page": docsWrite, "page_history": docsWrite, "validate_pages": docsWrite, "content_preview": docsWrite, "publish_pages": docsPublish, "retire_pages": docsPublish, "save_release": releasesWrite, "publish_release": releasesPublish, "create_version": versionsManage}
	for _, scope := range []string{"public", docsRead, docsWrite, docsPublish, releasesWrite, releasesPublish, versionsManage} {
		t.Run(scope, func(t *testing.T) {
			h := MCP(f, false)
			if scope != "public" {
				scopes := `["docs:read"]`
				if scope != docsRead {
					scopes = `["docs:read","` + scope + `"]`
				}
				h = authenticated(t, f, issue, `["example"]`, scopes)
			}
			cs := connect(t, h)
			tools, err := cs.ListTools(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, tool := range tools.Tools {
				names = append(names, tool.Name)
			}
			for name, required := range restricted {
				if slices.Contains(names, name) != (scope == required) {
					t.Errorf("unexpected access to %s", name)
				}
			}
			got := call(t, cs, "read_page", `{"id":"a"}`)
			if strings.Contains(got, "draft") != (scope == docsWrite || scope == docsPublish) {
				t.Fatal(got)
			}
			got = call(t, cs, "list_releases", `{"product":"example","locale":"en"}`)
			if strings.Contains(got, "draft notes") != (scope == releasesWrite || scope == releasesPublish) || strings.Contains(got, "private") {
				t.Fatal(got)
			}
			if scope != releasesPublish {
				rejected(t, cs, "publish_release", `{"product":"example","id":"1","revision":2}`, "")
			}
			if scope != docsPublish {
				rejected(t, cs, "retire_pages", `{"product":"example","refs":[{"id":"a","revision":1}]}`, "")
			}
			if scope != versionsManage {
				rejected(t, cs, "create_version", `{"product":"example","version":"2.0"}`, "")
			}
		})
	}
	if len(f.writes) != 0 {
		t.Fatal(f.writes)
	}
}

func TestCatalogTools(t *testing.T) {
	f := &catalogFixture{}
	f.current = published()
	f.current.Revision = 2
	cs := connect(t, authenticated(t, f, nil, `["example"]`, allScopes))
	const query = `{"product":"example","locale":"en"}`
	const release = `"product":"example","locale":"en","version":"1.10.0","generation":"1.0","date":"2026-02-01","title":"Release","changes":[{"kind":"added","text":"new"}]`
	for _, tc := range []struct{ name, args, want, exclude string }{
		{"list_versions", `{"product":"example"}`, "1.0", "private"},
		{"list_pages", `{"product":"example","version":"1.0"}`, "archived", "draft"},
		{"read_page", `{"id":"a","version":"1.0"}`, "archived", "draft"},
		{"page_links", `{"id":"a","version":"1.0"}`, `"c"`, `"b"`},
		{"search_pages", `{"product":"example","version":"1.0","query":"archived"}`, "archived", "draft"},
		{"get_changelog", query, "1.10.0", "private"},
		{"get_breaking_changes", query, "renamed", "added"},
		{"get_migration_guide", query, "upgrade", "1.9.0"},
		{"get_changes_between", `{"product":"example","locale":"en","from":"1.9.0","to":"1.10.0"}`, "1.10.0", "1.9.0"},
	} {
		got := call(t, cs, tc.name, tc.args)
		if !strings.Contains(got, tc.want) || strings.Contains(got, tc.exclude) {
			t.Errorf("%s: %s", tc.name, got)
		}
	}
	for _, name := range []string{"get_changelog", "list_releases", "get_migration_guide", "get_breaking_changes"} {
		rejected(t, cs, name, `{"product":"private","locale":"en"}`, "not found")
	}
	for _, tc := range []struct{ name, args string }{
		{"list_versions", `{"product":"private"}`}, {"create_version", `{"product":"private","version":"2.0"}`},
		{"read_page", `{"id":"b","version":"1.0"}`}, {"page_links", `{"id":"b","version":"1.0"}`},
		{"get_changes_between", `{"product":"private","locale":"en","from":"1.9.0","to":"1.10.0"}`},
		{"save_release", `{"id":"2","revision":2,` + release + `}`}, {"save_release", `{` + strings.Replace(release, "example", "private", 1) + `}`},
		{"publish_release", `{"product":"example","id":"2","revision":2}`}, {"publish_release", `{"product":"private","id":"1","revision":2}`},
		{"retire_pages", `{"product":"private","refs":[{"id":"a","revision":1}]}`},
	} {
		rejected(t, cs, tc.name, tc.args, "not found")
	}
	rejected(t, cs, "retire_pages", `{"product":"example","refs":[{"id":"a","revision":2}]}`, "conflict")
	rejected(t, cs, "publish_release", `{"product":"example","id":"1","revision":1}`, "conflict")
	rejected(t, cs, "create_version", `{"product":"example","version":"2.0","drafts":true}`, "")
	call(t, cs, "create_version", `{"product":"example","version":"2.0"}`)
	call(t, cs, "save_release", `{"id":"1","revision":2,`+release+`}`)
	call(t, cs, "publish_release", `{"product":"example","id":"1","revision":2}`)
	call(t, cs, "retire_pages", `{"product":"example","refs":[{"id":"a","revision":1}]}`)
	if !slices.Equal(f.writes, []string{"version", "release", "publish", "retire"}) || f.publications != 0 {
		t.Fatalf("unexpected writes: %v, %d publications", f.writes, f.publications)
	}
}
