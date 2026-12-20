package microdocs

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var _ Catalog = (*Store)(nil)

const component = `(0|[1-9][0-9]{0,8})`

var generationName = regexp.MustCompile(`^` + component + `\.` + component + `$`)

func validProduct(p string) bool { return len(p) <= 100 && segment.MatchString(p) }

// Only the last generation follows the live manifest. Earlier entries pin
// history, including an explicit empty map when no pages were public.
type generation struct {
	Name   string                 `json:"name"`
	Pins   map[string]int         `json:"pins"`
	Dates  map[string]string      `json:"dates,omitempty"`
	Guides map[string]GuideConfig `json:"guides,omitempty"`
}

func (snap snapshot) pins(product, version string) (map[string]int, map[string]string, error) {
	if version == "" {
		return snap.Versions, snap.PublishedAt, nil
	}
	list := snap.Generations[product]
	for i, g := range list {
		if g.Name != version {
			continue
		}
		if i == len(list)-1 {
			return snap.Versions, snap.PublishedAt, nil
		}
		if g.Pins == nil {
			return nil, nil, ErrInvalid
		}
		return g.Pins, g.Dates, nil
	}
	return nil, nil, ErrNotFound
}

// Versions returns newest generations first within each product.
func (s *Store) Versions(ctx context.Context, product string) ([]Version, error) {
	_, snap, err := current(ctx, s.runtime.Trusted())
	if err != nil {
		return nil, err
	}
	out := make([]Version, 0)
	for p, list := range snap.Generations {
		if product != "" && p != product {
			continue
		}
		for i := len(list) - 1; i >= 0; i-- {
			out = append(out, Version{Product: p, Version: list[i].Name, Current: i == len(list)-1})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Product < out[j].Product })
	return out, nil
}

func generationNumber(name string) int64 {
	major, minor, _ := strings.Cut(name, ".")
	a, _ := strconv.ParseInt(major, 10, 64)
	b, _ := strconv.ParseInt(minor, 10, 64)
	return a*1_000_000_000 + b
}

// CreateVersion archives the previous publication without cloning working copies.
func (s *Store) CreateVersion(ctx context.Context, product, version string) (Version, error) {
	if !validProduct(product) || !generationName.MatchString(version) {
		return Version{}, ErrInvalid
	}
	v := s.runtime.Trusted()
	r, snap, err := current(ctx, v)
	if err != nil {
		return Version{}, err
	}
	if snap.Generations == nil {
		snap.Generations = make(map[string][]generation)
	}
	list := snap.Generations[product]
	next := generation{Name: version}
	if len(list) > 0 {
		old := &list[len(list)-1]
		if generationNumber(version) <= generationNumber(old.Name) {
			return Version{}, ErrConflict
		}
		old.Pins = make(map[string]int)
		next.Guides = inheritGuides(old.Guides, version)
		old.Dates = make(map[string]string)
		err = s.scan(ctx, v, snap.Versions, func(d Document) {
			if d.Product == product {
				old.Pins[d.ID] = d.Revision
				old.Dates[d.ID] = snap.PublishedAt[d.ID]
			}
		})
		if err != nil {
			return Version{}, err
		}
	}
	snap.Generations[product] = append(list, next)
	if err = s.commit(ctx, r, snap); err != nil {
		return Version{}, err
	}
	return Version{Product: product, Version: version, Current: true}, nil
}

// GetVersion resolves an explicit generation in the document's product namespace.
func (s *Store) GetVersion(ctx context.Context, id, version string) (Document, error) {
	n, err := parseID(id)
	if err != nil {
		return Document{}, err
	}
	v := s.runtime.Trusted()
	_, snap, err := current(ctx, v)
	if err != nil {
		return Document{}, err
	}
	var product string
	if version != "" {
		if !generationName.MatchString(version) {
			return Document{}, ErrInvalid
		}
		head, err := v.Get(ctx, documents, n)
		if err != nil {
			return Document{}, storeError("get product", err)
		}
		product, _ = head.Data["product"].(string)
	}
	pins, dates, err := snap.pins(product, version)
	if err != nil {
		return Document{}, err
	}
	rev, ok := pins[id]
	if !ok {
		return Document{}, ErrNotFound
	}
	r, err := v.Revision(ctx, documents, n, int64(rev))
	if err != nil {
		return Document{}, storeError("read publication revision", err)
	}
	d, err := s.document(r)
	if err != nil {
		return Document{}, err
	}
	if version != "" && d.Product != product {
		return Document{}, ErrNotFound
	}
	d.PublishedAt = dates[id]
	return d, nil
}

// Retire drops only matching public revisions. The manifest CAS protects the
// public refs independently of edits to their working copies.
func (s *Store) Retire(ctx context.Context, product string, refs []Ref) error {
	if !validProduct(product) || len(refs) == 0 || len(refs) > 100 {
		return ErrInvalid
	}
	v := s.runtime.Trusted()
	r, snap, err := current(ctx, v)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		n, err := parseID(ref.ID)
		if err != nil || ref.Revision <= 0 {
			return ErrInvalid
		}
		if snap.Versions[ref.ID] != ref.Revision {
			return ErrConflict
		}
		doc, err := v.Revision(ctx, documents, n, int64(ref.Revision))
		if err != nil {
			return storeError("retire", err)
		}
		if doc.Data["product"] != product {
			return ErrInvalid
		}
		snap.removeGuideRoot(doc)
		delete(snap.Versions, ref.ID)
		delete(snap.PublishedAt, ref.ID)
	}
	return s.commit(ctx, r, snap)
}
