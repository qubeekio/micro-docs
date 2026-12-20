package microdocs

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func guideFixture(t *testing.T, s *Store) (GuideConfig, map[string]Document) {
	t.Helper()
	version(t, s, "frame", "0.3")
	docs := make(map[string]Document)
	var refs []Ref
	add := func(slug, parent string) {
		d := save(t, s, Document{Product: "frame", Locale: "ru", Slug: slug, Title: slug, Markdown: "body", ParentID: docs[parent].ID})
		docs[slug] = d
		refs = append(refs, ref(d))
	}
	config := GuideConfig{Product: "frame", Locale: "ru", Version: "0.3"}
	for _, sections := range [][]string{{"users", "users-auth", "users-profile", "users-base"}, {"developers", "developers-functions", "developers-customization", "developers-media"}} {
		root := sections[0]
		add(root, "")
		for _, section := range sections[1:] {
			add(section, root)
			add(section+"-start", section)
		}
		config.Guides = append(config.Guides, Guide{Key: root, Title: root, Roots: []string{root}, Hidden: sections,
			Landing: sections[1] + "-start", GroupLabels: map[string]string{root: "Group"}, ArticleLabels: map[string]string{sections[1] + "-start": "Start"}})
	}
	if err := s.Publish(t.Context(), refs); err != nil {
		t.Fatal(err)
	}
	return config, docs
}

func bindGuides(t *testing.T, s *Store, c GuideConfig) GuideConfig {
	t.Helper()
	got, err := s.SaveGuides(t.Context(), c)
	if err != nil || got.Revision != c.Revision+1 {
		t.Fatalf("bind %s revision %d: %v", c.Version, got.Revision, err)
	}
	return got
}

func TestGuideArchivesAndSearch(t *testing.T) {
	ctx := t.Context()
	connect := sqlite(t)
	s := connect()
	c, docs := guideFixture(t, s)
	version(t, s, "frame", "0.7")
	if err := s.Retire(ctx, "frame", []Ref{ref(docs["users-base-start"]), ref(docs["users-base"])}); err != nil {
		t.Fatal(err)
	}
	archive := bindGuides(t, s, c)
	if _, err := s.SaveGuides(ctx, archive); !errors.Is(err, ErrConflict) {
		t.Fatalf("archive rewrite: %v", err)
	}
	c.Version = "0.7"
	if _, err := s.SaveGuides(ctx, c); !errors.Is(err, ErrInvalid) {
		t.Fatalf("archived slug in current: %v", err)
	}
	c.Guides[0].Hidden = []string{"users-auth", "users-profile"}
	current := bindGuides(t, s, c)
	if _, err := s.SaveGuides(ctx, c); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale config: %v", err)
	}
	current.Guides[0].Title = "Current"
	bindGuides(t, s, current)
	version(t, s, "frame", "0.10")
	s.Close()
	s = connect()
	all, err := s.Guides(ctx, "", "")
	if err != nil || len(all) != 3 || all[0].Version != "0.10" || all[0].Revision != 1 || all[0].Guides[0].Title != "Current" || all[1].Revision != 2 || all[2].Guides[0].Title != "users" {
		t.Fatalf("inheritance: %+v %v", all, err)
	}
	en := save(t, s, Document{Product: "frame", Locale: "en", Slug: "developers", Title: "developers", Markdown: "body"})
	other := save(t, s, Document{Product: "other", Locale: "ru", Slug: "developers", Title: "developers", Markdown: "body"})
	if err := s.Publish(ctx, []Ref{ref(en), ref(other)}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		f      Filter
		drafts bool
		count  int
	}{
		{Filter{Product: "frame", Version: "0.3", Query: "body"}, false, 6},
		{Filter{Product: "frame", Version: "0.3"}, false, 14},
		{Filter{Product: "frame", Version: "0.7", Locale: "ru", Query: "body"}, false, 6},
		{Filter{Query: "developers", Slug: "developers"}, false, 2},
		{Filter{Query: "developers", Slug: "developers"}, true, 3},
		{Filter{Query: "users", Slug: "users"}, false, 1},
	} {
		got, err := s.List(ctx, test.f, test.drafts)
		if err != nil || len(got) != test.count {
			t.Errorf("search %+v: %d %v", test, len(got), err)
		}
	}
}

func TestGuidePublication(t *testing.T) {
	ctx := t.Context()
	s := sqlite(t)()
	c, docs := guideFixture(t, s)
	bindGuides(t, s, c)
	first := save(t, s, Document{Locale: "ru", Product: "frame", Slug: "first", Title: "First", Markdown: "body"})
	second := save(t, s, Document{Locale: "ru", Product: "frame", Slug: "second", Title: "Second", Markdown: "body"})
	batch := []Ref{ref(second), ref(first)}
	if err := s.Validate(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if err := s.Publish(ctx, batch); err != nil {
		t.Fatal(err)
	}
	check := func(rev int, roots ...string) {
		t.Helper()
		got, err := s.Guides(ctx, "frame", "ru")
		if err != nil || len(got) != 1 || got[0].Revision != rev || !slices.Equal(got[0].Guides[0].Roots, roots) {
			t.Fatalf("roots: %+v %v", got, err)
		}
	}
	check(2, "users", "second", "first")
	if err := s.Retire(ctx, "frame", []Ref{ref(second)}); err != nil {
		t.Fatal(err)
	}
	check(3, "users", "first")
	landing := docs["users-auth-start"]
	if err := s.Retire(ctx, "frame", []Ref{ref(first), ref(landing)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("retire landing: %v", err)
	}
	renamed := landing
	renamed.Slug = "renamed"
	renamed = save(t, s, renamed)
	if err := s.Validate(ctx, []Ref{ref(renamed)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("validate rename: %v", err)
	}
	if err := s.Publish(ctx, []Ref{ref(renamed)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("publish rename: %v", err)
	}
	renamed.Slug, renamed.ParentID = landing.Slug, docs["developers"].ID
	moved := save(t, s, renamed)
	if err := s.Publish(ctx, []Ref{ref(moved)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("publish move: %v", err)
	}
	check(3, "users", "first")
	if got, err := s.Get(ctx, landing.ID, false); err != nil || got.Revision != landing.Revision {
		t.Fatalf("lost pin: %+v %v", got, err)
	}
}

func TestGuideCAS(t *testing.T) {
	ctx := t.Context()
	s := sqlite(t)()
	c, _ := guideFixture(t, s)
	c = bindGuides(t, s, c)
	results := make(chan error, 2)
	for _, title := range []string{"A", "B"} {
		update := c
		update.Guides = slices.Clone(c.Guides)
		update.Guides[0].Title = title
		go func() {
			_, err := s.SaveGuides(ctx, update)
			results <- err
		}()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, ErrConflict) || b == nil && errors.Is(a, ErrConflict)) {
		t.Fatalf("expected one successful update: %v / %v", a, b)
	}
}

func TestGuideValidation(t *testing.T) {
	s := sqlite(t)()
	c, _ := guideFixture(t, s)
	for name, mutate := range map[string]func(*Guide){
		"blank":            func(g *Guide) { g.Title = " " },
		"duplicate key":    func(g *Guide) { g.Key = "developers" },
		"duplicate root":   func(g *Guide) { g.Roots = []string{"users", "users"} },
		"overlap":          func(g *Guide) { g.Roots = []string{"users", "users-auth"} },
		"unknown root":     func(g *Guide) { g.Roots = []string{"missing"} },
		"foreign landing":  func(g *Guide) { g.Landing = "developers-media-start" },
		"hidden landing":   func(g *Guide) { g.Landing = "users" },
		"hidden leaf":      func(g *Guide) { g.Hidden = []string{"users-base-start"} },
		"duplicate hidden": func(g *Guide) { g.Hidden = []string{"users", "users"} },
		"foreign hidden":   func(g *Guide) { g.Hidden = []string{"developers"} },
		"missing label":    func(g *Guide) { g.ArticleLabels = map[string]string{"absent": "Label"} },
		"too long":         func(g *Guide) { g.Title = strings.Repeat("я", 201) },
	} {
		t.Run(name, func(t *testing.T) {
			bad := c
			bad.Guides = slices.Clone(c.Guides)
			mutate(&bad.Guides[0])
			if _, err := s.SaveGuides(t.Context(), bad); !errors.Is(err, ErrInvalid) {
				t.Fatalf("invalid guide: %v", err)
			}
		})
	}
	bindGuides(t, s, c)
}
