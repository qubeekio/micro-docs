package microdocs

import (
	"errors"
	"strings"
	"testing"

	"github.com/qubeekio/micro/core"
)

func version(t *testing.T, s *Store, product, name string) {
	t.Helper()
	got, err := s.CreateVersion(t.Context(), product, name)
	if err != nil || !got.Current || got.Version != name || got.Product != product {
		t.Fatalf("create version: %+v %v", got, err)
	}
}

func TestGenerations(t *testing.T) {
	ctx := t.Context()
	connect := sqlite(t)
	s := connect()
	d := Document{Product: "micro", Locale: "ru", Slug: "start", Title: "Start", Markdown: "old", Order: 10}
	a := save(t, s, d)
	d.Slug = "second"
	d.Order = 1
	b := save(t, s, d)
	d.Slug = "third"
	c := save(t, s, d)
	d.Product = "other"
	outside := save(t, s, d)
	if err := s.Publish(ctx, []Ref{ref(a), ref(b), ref(c), ref(outside)}); err != nil {
		t.Fatal(err)
	}
	version(t, s, "micro", "1.0")
	version(t, s, "other", "1.0")
	a.Markdown = "new"
	a.Order = 0
	draft := save(t, s, a)
	version(t, s, "micro", "1.2")
	got, err := s.GetVersion(ctx, a.ID, "1.2")
	if err != nil || got.Revision != a.Revision || got.Markdown != "old" || got.PublishedAt == "" {
		t.Fatalf("inherit: %+v %v", got, err)
	}
	if err = s.Publish(ctx, []Ref{ref(draft)}); err != nil {
		t.Fatal(err)
	}
	if err = s.Retire(ctx, "micro", []Ref{ref(outside)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("foreign retire %v", err)
	}
	if err = s.Retire(ctx, "micro", []Ref{ref(a)}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale retire %v", err)
	}
	if err = s.Retire(ctx, "micro", []Ref{ref(c)}); err != nil {
		t.Fatal(err)
	}
	version(t, s, "micro", "1.10")
	s.Close()
	s = connect()
	list, err := s.Versions(ctx, "")
	if err != nil || len(list) != 4 || list[0].Version != "1.10" || !list[0].Current || list[1].Current || list[3].Product != "other" {
		t.Fatalf("versions: %+v %v", list, err)
	}
	old, err := s.List(ctx, Filter{Product: "micro", Version: "1.0"}, false)
	if err != nil || len(old) != 3 || old[0].ID != b.ID || old[1].ID != c.ID || old[2].Markdown != "old" || old[2].Order != 10 || old[2].PublishedAt != got.PublishedAt {
		t.Fatalf("archive: %+v %v", old, err)
	}
	now, err := s.List(ctx, Filter{Product: "micro"}, false)
	if err != nil || len(now) != 2 || now[0].Markdown != "new" {
		t.Fatalf("current: %+v %v", now, err)
	}
	if _, err = s.GetVersion(ctx, c.ID, "1.0"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetVersion(ctx, c.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("retired %v", err)
	}
	if _, err = s.GetVersion(ctx, outside.ID, "1.2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("product leak %v", err)
	}
	if _, err = s.List(ctx, Filter{Product: "micro", Version: "1.0"}, true); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	for _, name := range []string{"1.2", "1.10", "1", "v2.0", "2.01"} {
		if _, err = s.CreateVersion(ctx, "micro", name); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
	draft.Product = "other"
	if _, err = s.Save(ctx, draft); !errors.Is(err, ErrInvalid) {
		t.Fatalf("product changed %v", err)
	}
}

func TestComponentReleases(t *testing.T) {
	ctx := t.Context()
	s := sqlite(t)()
	version(t, s, "frame", "0.7")
	input := Release{Product: "frame", Locale: "ru", Version: "0.5.2", Generation: "0.7", Date: "2026-11-18", Title: "Fix", Changes: []Change{{Kind: "fixed", Text: "Fix"}}}
	for _, bad := range []string{"", "../php", "UI"} {
		input.Component = bad
		if _, err := s.SaveRelease(ctx, input); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
	for _, name := range []string{"ui", "php"} {
		input.Component = name
		r, err := s.SaveRelease(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.PublishRelease(ctx, "frame", Ref{r.ID, r.Revision}); err != nil {
			t.Fatal(err)
		}
		if _, err = s.SaveRelease(ctx, input); !errors.Is(err, ErrConflict) {
			t.Fatal("duplicate", err)
		}
		r.Component = "other"
		if _, err = s.SaveRelease(ctx, r); !errors.Is(err, ErrInvalid) {
			t.Fatal("component changed", err)
		}
	}
	rows, err := s.Releases(ctx, "frame", "ru", false)
	if err != nil || len(rows) != 2 || rows[0].ID == rows[1].ID || rows[0].Component == rows[1].Component {
		t.Fatal(rows, err)
	}
}

func TestReleaseLifecycle(t *testing.T) {
	ctx := t.Context()
	s := sqlite(t)()
	version(t, s, "micro", "1.0")
	version(t, s, "other", "1.0")
	d := Document{Product: "micro", Locale: "en", Slug: "start", Title: "Start", Markdown: "public"}
	en := save(t, s, d)
	d.Locale = "ru"
	ru := save(t, s, d)
	if err := s.Publish(ctx, []Ref{ref(en)}); err != nil {
		t.Fatal(err)
	}
	input := Release{Product: "micro", Locale: "ru", Version: "1.2.3", Generation: "1.0", Date: "2026-01-02", Title: "Release", Migration: "steps", Changes: []Change{{Kind: "breaking", Text: "change", Slug: "start"}, {Kind: "fixed", Text: "fix"}}}
	r, err := s.SaveRelease(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveRelease(ctx, input); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate %v", err)
	}
	if err = s.PublishRelease(ctx, "other", Ref{r.ID, r.Revision}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("foreign publish %v", err)
	}
	if err = s.PublishRelease(ctx, "micro", Ref{r.ID, r.Revision}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("wrong locale %v", err)
	}
	if err = s.Publish(ctx, []Ref{ref(ru)}); err != nil {
		t.Fatal(err)
	}
	if rs, err := s.Releases(ctx, "", "", false); err != nil || len(rs) != 0 {
		t.Fatalf("draft leak %+v %v", rs, err)
	}
	if err = s.PublishRelease(ctx, "micro", Ref{r.ID, r.Revision}); err != nil {
		t.Fatal(err)
	}
	foreign := r
	foreign.Product = "other"
	if _, err = s.SaveRelease(ctx, foreign); !errors.Is(err, ErrInvalid) {
		t.Fatalf("product changed %v", err)
	}
	r.Title = "edited"
	next, err := s.SaveRelease(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveRelease(ctx, r); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale save %v", err)
	}
	if err = s.PublishRelease(ctx, "micro", Ref{r.ID, r.Revision}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale publish %v", err)
	}
	live, err := s.Releases(ctx, "micro", "ru", false)
	if err != nil || len(live) != 1 || live[0].Title != "Release" || live[0].Migration != "steps" || len(live[0].Changes) != 2 {
		t.Fatalf("live %+v %v", live, err)
	}
	drafts, err := s.Releases(ctx, "", "", true)
	if err != nil || len(drafts) != 1 || drafts[0].Title != "edited" {
		t.Fatalf("draft %+v %v", drafts, err)
	}
	if err = s.Retire(ctx, "micro", []Ref{ref(ru)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("broken reference %v", err)
	}
	version(t, s, "micro", "2.0")
	if err = s.Retire(ctx, "micro", []Ref{ref(ru)}); err != nil {
		t.Fatal(err)
	}
	if err = s.PublishRelease(ctx, "micro", Ref{next.ID, next.Revision}); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Release){func(r *Release) { r.Date = "2026-02-29" }, func(r *Release) { r.Generation = "3.0" }, func(r *Release) { r.Version = "v1.0.0" }, func(r *Release) { r.Changes = nil }, func(r *Release) { r.Changes = []Change{{Kind: "unknown", Text: "change"}} }} {
		bad := input
		change(&bad)
		if _, err = s.SaveRelease(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid release %+v %v", bad, err)
		}
	}
}

func TestEmptyArchiveAndManifestCAS(t *testing.T) {
	ctx := t.Context()
	s := sqlite(t)()
	version(t, s, "micro", "1.0")
	d := Document{Product: "micro", Locale: "ru", Slug: "intro", Title: "Intro", Markdown: "Body"}
	a := save(t, s, d)
	record, stale, err := proposal(ctx, s.runtime.Trusted(), []Ref{ref(a)})
	if err != nil {
		t.Fatal(err)
	}
	version(t, s, "micro", "2.0")
	if err = s.commit(ctx, record, stale); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale manifest: %v", err)
	}
	if err = s.Publish(ctx, []Ref{ref(a)}); err != nil {
		t.Fatal(err)
	}
	old, err := s.List(ctx, Filter{Product: "micro", Version: "1.0"}, false)
	if err != nil || len(old) != 0 {
		t.Fatalf("empty archive leaked %+v %v", old, err)
	}
	r, err := s.SaveRelease(ctx, Release{Product: "micro", Locale: "ru", Version: "1.0.1", Generation: "1.0", Date: "2026-01-01", Title: "Fix", Changes: []Change{{Kind: "fixed", Text: "fix", Slug: "intro"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.PublishRelease(ctx, "micro", Ref{r.ID, r.Revision}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("archive linked current article: %v", err)
	}
	d.RelatedIDs = []string{a.ID}
	d.Locale = "en"
	b := save(t, s, d)
	if err = s.Publish(ctx, []Ref{ref(b)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cross-locale relation: %v", err)
	}
	d.Locale = "ru"
	d.Product = "other"
	c := save(t, s, d)
	if err = s.Publish(ctx, []Ref{ref(c)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cross-product relation: %v", err)
	}
}

func TestManifestLimitAndLegacyOrder(t *testing.T) {
	ctx := t.Context()
	s := sqlite(t)()
	r, err := s.runtime.Write(ctx, core.Mutation{Actor: actor, Collection: documents, Action: "create", Data: core.Data{"route": "en/test/legacy", "product": "test", "language": "en", "slug": "legacy", "title": "legacy", "body": "legacy"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Publish(ctx, []Ref{{key(r.ID), int(r.Revision)}}); err != nil {
		t.Fatal(err)
	}
	record, snap, err := current(ctx, s.runtime.Trusted())
	if err != nil {
		t.Fatal(err)
	}
	snap.PublishedAt[key(r.ID)] = strings.Repeat(`"`, 300000)
	if err = s.commit(ctx, record, snap); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversize %v", err)
	}
	got, err := s.Get(ctx, key(r.ID), false)
	if err != nil || got.Order != 0 || got.PublishedAt == "" || len(got.PublishedAt) > 50 {
		t.Fatalf("legacy %+v %v", got, err)
	}
}
