package microdocs

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qubeekio/micro/core"
)

func open(ctx context.Context, driver, dsn string) (*Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "microdocs-test-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	rt, err := core.OpenWith(&core.Config{SchemaDir: dir, DBDriver: driver, DBDSN: dsn}, Extension())
	if err != nil {
		return nil, err
	}
	return Bind(rt), nil
}

func (s *Store) Close() { _ = s.runtime.Close() }

func sqlite(t *testing.T) func() *Store {
	path := filepath.Join(t.TempDir(), "docs.db")
	return func() *Store {
		s, err := open(t.Context(), "sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
}

func save(t *testing.T, s *Store, d Document) Document {
	t.Helper()
	got, err := s.Save(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func ref(d Document) Ref { return Ref{ID: d.ID, Revision: d.Revision} }

func TestPublication(t *testing.T) { exercise(t, sqlite(t)) }

func TestPublicationAcrossPages(t *testing.T) {
	s := sqlite(t)()
	ctx := t.Context()
	batch := make([]Ref, 0, 100)
	for i := range 201 {
		d := save(t, s, Document{Locale: "ru", Product: "docs", Slug: "page-" + key(int64(i)), Title: "Title", Markdown: "Content"})
		batch = append(batch, ref(d))
		if len(batch) == 100 || i == 200 {
			if err := s.Publish(ctx, batch); err != nil {
				t.Fatal(err)
			}
			batch = batch[:0]
		}
	}
	docs, err := s.List(ctx, Filter{}, false)
	if err != nil || len(docs) != 201 {
		t.Fatalf("published %d: %v", len(docs), err)
	}
}

func TestConcurrentCAS(t *testing.T) {
	s := sqlite(t)()
	ctx := t.Context()
	d := save(t, s, Document{Locale: "en", Product: "micro", Slug: "cas", Title: "Title", Markdown: "Body"})
	results := make(chan error, 2)
	for range 2 {
		go func() { _, err := s.Save(ctx, d); results <- err }()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, ErrConflict) || b == nil && errors.Is(a, ErrConflict)) {
		t.Fatalf("expected one successful patch: %v / %v", a, b)
	}
}

func exercise(t *testing.T, connect func() *Store) {
	ctx := t.Context()
	s := connect()
	root := save(t, s, Document{Locale: "ru", Product: strings.ToLower(rand.Text()), Slug: "root", Title: "Заголовок", Markdown: "Начало", Release: "v1"})
	child := save(t, s, Document{Locale: root.Locale, Product: root.Product, Slug: "child", Title: "Раздел", Markdown: "Описание", ParentID: root.ID, RelatedIDs: []string{root.ID}})
	if _, err := s.Get(ctx, root.ID, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("draft visible: %v", err)
	}
	if err := s.Validate(ctx, []Ref{ref(child)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing target: %v", err)
	}
	batch := []Ref{ref(child), ref(root)}
	if err := s.Validate(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if err := s.Publish(ctx, batch); err != nil {
		t.Fatal(err)
	}
	old := root
	root.Markdown = "Изменено"
	root = save(t, s, root)
	if _, err := s.Save(ctx, old); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale patch: %v", err)
	}
	child.ParentID = ""
	child.RelatedIDs = nil
	child = save(t, s, child)
	if err := s.Publish(ctx, []Ref{ref(child), ref(old)}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale publication: %v", err)
	}
	s.Close()
	s = connect()
	got, err := s.Get(ctx, child.ID, false)
	if err != nil || got.ParentID != root.ID || len(got.RelatedIDs) != 1 || got.RelatedIDs[0] != root.ID {
		t.Fatalf("partial publication: %+v %v", got, err)
	}
	list, err := s.List(ctx, Filter{Product: root.Product, Locale: "ru", Slug: "root", Query: "НАЧАЛО"}, false)
	if err != nil || len(list) != 1 || list[0].Release != "v1" {
		t.Fatalf("live search: %+v %v", list, err)
	}
	history, err := s.History(ctx, root.ID)
	if err != nil || len(history) != 2 || history[0].Markdown != root.Markdown || history[1].Markdown != old.Markdown {
		t.Fatalf("history: %+v %v", history, err)
	}
	root.ParentID = child.ID
	root = save(t, s, root)
	if err := s.Publish(ctx, []Ref{ref(root)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cycle through live child: %v", err)
	}
	if err := s.Publish(ctx, []Ref{ref(root), ref(child)}); err != nil {
		t.Fatal(err)
	}
	got, err = s.Get(ctx, child.ID, false)
	if err != nil || got.ParentID != "" || len(got.RelatedIDs) != 0 || got.Revision != child.Revision {
		t.Fatalf("cleared references: %+v %v", got, err)
	}
}

func TestInvalidInput(t *testing.T) {
	s := sqlite(t)()
	ctx := t.Context()
	d := Document{Product: "micro", Locale: "en", Slug: "get-started", Title: "Start", Markdown: "body"}
	for _, change := range []func(*Document){
		func(d *Document) { d.Locale = "de" },
		func(d *Document) { d.Product = "Bad" },
		func(d *Document) { d.Slug = "../" },
		func(d *Document) { d.Release = "r\n" },
		func(d *Document) { d.RelatedIDs = []string{"01"} },
		func(d *Document) { d.ParentID = "999" },
		func(d *Document) { d.Title = " " },
		func(d *Document) { d.Markdown = "" },
		func(d *Document) { d.Revision = 1 },
	} {
		bad := d
		change(&bad)
		if _, err := s.Save(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %+v: %v", bad, err)
		}
	}
	a := save(t, s, d)
	if _, err := s.Save(ctx, d); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate route: %v", err)
	}
	for _, batch := range [][]Ref{nil, {ref(a), ref(a)}, {{ID: a.ID}}, make([]Ref, 101)} {
		if err := s.Publish(ctx, batch); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted batch %+v: %v", batch, err)
		}
	}
}
