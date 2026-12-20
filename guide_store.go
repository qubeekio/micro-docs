package microdocs

import (
	"context"
	"slices"
	"sort"

	"github.com/qubeekio/micro/core"
)

var _ GuideStore = (*Store)(nil)

func (snap snapshot) hiddenRoutes(f Filter) map[string]bool {
	hidden := make(map[string]bool)
	for product, list := range snap.Generations {
		if f.Product != "" && product != f.Product {
			continue
		}
		for i := len(list) - 1; i >= 0; i-- {
			if f.Version != "" && list[i].Name != f.Version {
				continue
			}
			for locale, config := range list[i].Guides {
				for _, guide := range config.Guides {
					for _, slug := range guide.Hidden {
						hidden[route(Document{Product: product, Locale: locale, Slug: slug})] = true
					}
				}
			}
			break
		}
	}
	return hidden
}

// Guides returns only explicit bindings, newest generation first per product.
func (s *Store) Guides(ctx context.Context, product, locale string) ([]GuideConfig, error) {
	_, snap, err := current(ctx, s.runtime.Trusted())
	if err != nil {
		return nil, err
	}
	out := make([]GuideConfig, 0)
	for p, list := range snap.Generations {
		if product != "" && product != p {
			continue
		}
		for _, g := range list {
			for lang, config := range g.Guides {
				if locale == "" || locale == lang {
					out = append(out, config)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Product != b.Product {
			return a.Product < b.Product
		}
		if a.Version != b.Version {
			return generationNumber(a.Version) > generationNumber(b.Version)
		}
		return a.Locale < b.Locale
	})
	return out, nil
}

// SaveGuides guards the editor's revision and the entire publication separately.
func (s *Store) SaveGuides(ctx context.Context, config GuideConfig) (GuideConfig, error) {
	if !validProduct(config.Product) || !generationName.MatchString(config.Version) ||
		(config.Locale != "ru" && config.Locale != "en") || config.Revision < 0 || !validGuideFields(config.Guides) {
		return GuideConfig{}, ErrInvalid
	}
	v := s.runtime.Trusted()
	record, snap, err := current(ctx, v)
	if err != nil {
		return GuideConfig{}, err
	}
	list := snap.Generations[config.Product]
	for i := range list {
		g := &list[i]
		if g.Name != config.Version {
			continue
		}
		archived := i != len(list)-1
		old, exists := g.Guides[config.Locale]
		if archived && exists || old.Revision != config.Revision {
			return GuideConfig{}, ErrConflict
		}
		// Live navigation is checked by the write policy. Archive pins never
		// change, so only their first binding needs to read historical documents.
		if archived {
			if g.Pins == nil {
				return GuideConfig{}, ErrInvalid
			}
			tree := make(map[string]Document, len(g.Pins))
			if err := s.scan(ctx, v, g.Pins, func(d Document) { d.Markdown = ""; tree[d.ID] = d }); err != nil {
				return GuideConfig{}, err
			}
			if len(tree) != len(g.Pins) {
				return GuideConfig{}, ErrNotFound
			}
			if err := checkGuideTree(config, tree); err != nil {
				return GuideConfig{}, err
			}
		}
		if g.Guides == nil {
			g.Guides = make(map[string]GuideConfig)
		}
		config.Revision++
		g.Guides[config.Locale] = config
		if err := s.commit(ctx, record, snap); err != nil {
			return GuideConfig{}, err
		}
		return config, nil
	}
	return GuideConfig{}, ErrInvalid
}

func inheritGuides(previous map[string]GuideConfig, version string) map[string]GuideConfig {
	next := make(map[string]GuideConfig, len(previous))
	for locale, config := range previous {
		config.Version, config.Revision = version, 1
		next[locale] = config
	}
	return next
}

func (snap snapshot) assignNewRoots(ctx context.Context, v *core.TrustedReader, added []int64) error {
	if len(added) == 0 || len(snap.Generations) == 0 {
		return nil
	}
	heads, err := v.GetMany(ctx, documents, added)
	if err != nil {
		return storeError("read new guide roots", err)
	}
	changed := make(map[string]bool)
	for _, id := range added {
		r := heads[id]
		product, _ := r.Data["product"].(string)
		locale, _ := r.Data["language"].(string)
		list := snap.Generations[product]
		if len(list) == 0 || r.Data["parent"] != nil {
			continue
		}
		bindings := list[len(list)-1].Guides
		config, ok := bindings[locale]
		if !ok {
			continue
		}
		slug, _ := r.Data["slug"].(string)
		first := &config.Guides[0]
		first.Roots = append(first.Roots, slug)
		if !changed[product+"/"+locale] {
			config.Revision++
			changed[product+"/"+locale] = true
		}
		bindings[locale] = config
	}
	return nil
}

func (snap snapshot) removeGuideRoot(doc core.Record) {
	product, _ := doc.Data["product"].(string)
	locale, _ := doc.Data["language"].(string)
	slug, _ := doc.Data["slug"].(string)
	list := snap.Generations[product]
	if len(list) == 0 {
		return
	}
	bindings := list[len(list)-1].Guides
	config := bindings[locale]
	for i := range config.Guides {
		guide := &config.Guides[i]
		if j := slices.Index(guide.Roots, slug); j >= 0 {
			guide.Roots = slices.Delete(guide.Roots, j, j+1)
			config.Revision++
			bindings[locale] = config
			return
		}
	}
}
