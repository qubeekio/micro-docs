package microdocs

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/qubeekio/micro/core"
)

// A single CAS is the visibility boundary. Micro can only publish one record
// per write, so readers resolve immutable revisions pinned by this manifest.
type snapshot struct {
	Versions        map[string]int          `json:"versions"`
	PublishedAt     map[string]string       `json:"publishedAt,omitempty"`
	Generations     map[string][]generation `json:"generations,omitempty"`
	Releases        map[string]int          `json:"releases,omitempty"`
	selected        []int64
	selectedRelease int64
}

func current(ctx context.Context, v *core.TrustedReader) (core.Record, snapshot, error) {
	p, err := v.Scan(ctx, publications, core.ScanOptions{Limit: 1})
	if err != nil {
		return core.Record{}, snapshot{}, storeError("read publication", err)
	}
	if len(p.Items) == 0 {
		return core.Record{}, snapshot{Versions: make(map[string]int)}, nil
	}
	r := p.Items[0]
	snap, err := decode(r)
	return r, snap, err
}

func decode(r core.Record) (snapshot, error) {
	var snap snapshot
	raw, _ := r.Data["snapshot"].(string)
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		return snapshot{}, fmt.Errorf("microdocs: decode publication: %w", err)
	}
	if snap.Versions == nil {
		return snapshot{}, fmt.Errorf("microdocs: missing publication versions")
	}
	return snap, nil
}

// Get reads a pinned revision unless a trusted caller requests working copies.
func (s *Store) Get(ctx context.Context, id string, drafts bool) (Document, error) {
	if !drafts {
		return s.GetVersion(ctx, id, "")
	}
	n, err := parseID(id)
	if err != nil {
		return Document{}, err
	}
	r, err := s.runtime.Trusted().Get(ctx, documents, n)
	if err != nil {
		return Document{}, storeError("get", err)
	}
	return s.document(r)
}

// List pins a single database snapshot across all pages.
func (s *Store) List(ctx context.Context, f Filter, drafts bool) ([]Document, error) {
	if f.Version != "" && (drafts || !validProduct(f.Product) || !generationName.MatchString(f.Version)) {
		return nil, ErrInvalid
	}
	docs := make([]Document, 0)
	query := strings.ToLower(strings.TrimSpace(f.Query))
	err := s.runtime.Trusted().View(ctx, func(v *core.TrustedView) error {
		var versions map[string]int
		var publishedAt map[string]string
		var hidden map[string]bool
		if !drafts {
			_, snap, err := current(ctx, v)
			if err != nil {
				return err
			}
			versions, publishedAt, err = snap.pins(f.Product, f.Version)
			if err != nil {
				return err
			}
			if query != "" {
				hidden = snap.hiddenRoutes(f)
			}
		}
		return s.scan(ctx, v, versions, func(d Document) {
			if f.Locale != "" && d.Locale != f.Locale || f.Product != "" && d.Product != f.Product || f.Slug != "" && d.Slug != f.Slug {
				return
			}
			if query != "" && (hidden[route(d)] || !strings.Contains(strings.ToLower(d.Title+"\n"+d.Slug+"\n"+d.Markdown), query)) {
				return
			}
			d.PublishedAt = publishedAt[d.ID]
			docs = append(docs, d)
		})
	})
	if err != nil {
		return nil, storeError("list", err)
	}
	sort.SliceStable(docs, func(i, j int) bool { return docs[i].Order < docs[j].Order })
	return docs, nil
}

func (s *Store) scan(ctx context.Context, v *core.TrustedReader, versions map[string]int, visit func(Document)) error {
	return scanRecords(ctx, v, documents, versions, func(r core.Record) error {
		d, err := s.document(r)
		if err != nil {
			return err
		}
		visit(d)
		return nil
	})
}

// Most heads match their pinned revision. Only fetch history for changed drafts.
// A nil map is reserved for private working copies.
func scanRecords(ctx context.Context, v *core.TrustedReader, collection string, versions map[string]int, visit func(core.Record) error) error {
	opts := core.ScanOptions{Limit: 200}
	for {
		page, err := v.Scan(ctx, collection, opts)
		if err != nil {
			return storeError("scan "+collection, err)
		}
		for _, r := range page.Items {
			if versions != nil {
				rev, ok := versions[key(r.ID)]
				if !ok {
					continue
				}
				if int(r.Revision) != rev {
					r, err = v.Revision(ctx, collection, r.ID, int64(rev))
					if err != nil {
						return storeError("read revision", err)
					}
				}
			}
			if err := visit(r); err != nil {
				return err
			}
		}
		if page.Next == 0 {
			return nil
		}
		opts.AfterID = page.Next
	}
}

func proposal(ctx context.Context, v *core.TrustedReader, refs []Ref) (core.Record, snapshot, error) {
	if len(refs) == 0 || len(refs) > 100 {
		return core.Record{}, snapshot{}, fmt.Errorf("%w: expected 1 to 100 references", ErrInvalid)
	}
	r, snap, err := current(ctx, v)
	if err != nil {
		return core.Record{}, snapshot{}, err
	}
	seen := make(map[string]bool, len(refs))
	var added []int64
	for _, ref := range refs {
		id, err := parseID(ref.ID)
		if err != nil || ref.Revision <= 0 || seen[ref.ID] {
			return core.Record{}, snapshot{}, fmt.Errorf("%w: publication reference", ErrInvalid)
		}
		seen[ref.ID] = true
		if snap.Versions[ref.ID] == 0 {
			added = append(added, id)
		}
		snap.selected = append(snap.selected, id)
		snap.Versions[ref.ID] = ref.Revision
	}
	if err := snap.assignNewRoots(ctx, v, added); err != nil {
		return core.Record{}, snapshot{}, err
	}
	return r, snap, nil
}

// Validate checks the proposed tree without modifying publication history.
func (s *Store) Validate(ctx context.Context, refs []Ref) error {
	return s.runtime.Trusted().View(ctx, func(v *core.TrustedView) error {
		_, snap, err := proposal(ctx, v, refs)
		if err != nil {
			return err
		}
		return s.check(ctx, v, snap)
	})
}

// Publish atomically advances all selected references or none of them.
func (s *Store) Publish(ctx context.Context, refs []Ref) error {
	r, snap, err := proposal(ctx, s.runtime.Trusted(), refs)
	if err != nil {
		return err
	}
	if snap.PublishedAt == nil {
		snap.PublishedAt = make(map[string]string)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, ref := range refs {
		snap.PublishedAt[ref.ID] = now
	}
	return s.commit(ctx, r, snap)
}

func (s *Store) commit(ctx context.Context, r core.Record, snap snapshot) error {
	if snap.selected == nil {
		snap.selected = []int64{}
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return fmt.Errorf("microdocs: encode publication: %w", err)
	}
	// Micro locks relation targets before invoking the policy. Only the current
	// batch needs these locks; the rest of the snapshot pins immutable history.
	m := core.Mutation{Actor: actor, Collection: publications, Action: "create",
		Data: core.Data{"snapshot": string(raw), "selected": snap.selected, "selected_release": nil}}
	if snap.selectedRelease != 0 {
		m.Data["selected_release"] = snap.selectedRelease
	}
	// Validate the escaped envelope, not just the inner snapshot, against Micro's 1 MiB limit.
	if err := s.schema[publications].Validate(m.Data); err != nil {
		return storeError("publication manifest", err)
	}
	if r.ID != 0 {
		m.Action, m.ID, m.Revision = "patch", r.ID, r.Revision
	}
	if _, err = s.runtime.Write(ctx, m); err != nil {
		return storeError("publish", err)
	}
	return nil
}

func (s *Store) policy(ctx context.Context, v *core.WriteView, c core.Change) error {
	if c.After.Head == nil || (c.Action != "create" && c.Action != "patch") {
		return ErrInvalid
	}
	if c.Collection != publications {
		if before, after := c.Before.Head, c.After.Head; before != nil && after != nil {
			if before.Data["product"] != after.Data["product"] || before.Data["language"] != after.Data["language"] ||
				c.Collection == releases && before.Data["route"] != after.Data["route"] {
				return ErrInvalid
			}
		}
		return nil
	}
	snap, err := decode(*c.After.Head)
	if err != nil {
		return err
	}
	snap.selected, err = s.schema[publications].Fields["selected"].RelationIDs(c.After.Head.Data["selected"])
	if err != nil {
		return storeError("decode selection", err)
	}
	ids, err := s.schema[publications].Fields["selected_release"].RelationIDs(c.After.Head.Data["selected_release"])
	if err != nil {
		return storeError("decode release selection", err)
	}
	for _, id := range ids {
		snap.selectedRelease = id
		head, err := v.Get(ctx, releases, id)
		if err != nil {
			return storeError("verify release", err)
		}
		if int(head.Revision) != snap.Releases[key(id)] {
			return ErrConflict
		}
	}
	return s.check(ctx, v, snap)
}

func (s *Store) check(ctx context.Context, v *core.TrustedReader, snap snapshot) error {
	heads, err := v.GetMany(ctx, documents, snap.selected)
	if err != nil {
		return storeError("verify revisions", err)
	}
	for _, id := range snap.selected {
		head, ok := heads[id]
		if !ok {
			return ErrNotFound
		}
		if head.Revision != int64(snap.Versions[key(id)]) {
			return fmt.Errorf("%w: document %d", ErrConflict, id)
		}
	}
	tree := make(map[string]Document, len(snap.Versions))
	if err := s.scan(ctx, v, snap.Versions, func(d Document) { d.Markdown = ""; tree[d.ID] = d }); err != nil {
		return err
	}
	if len(tree) != len(snap.Versions) {
		return ErrNotFound
	}
	if err := validateTree(tree); err != nil {
		return err
	}
	if err := snap.checkLiveGuides(tree); err != nil {
		return err
	}
	return s.checkReleases(ctx, v, snap, tree)
}

func validateTree(tree map[string]Document) error {
	routes := make(map[string]bool, len(tree))
	done := make(map[string]bool, len(tree))
	for id, d := range tree {
		if routes[route(d)] {
			return fmt.Errorf("%w: duplicate route", ErrInvalid)
		}
		routes[route(d)] = true
		for _, target := range d.RelatedIDs {
			if other, ok := tree[target]; !ok || other.Product != d.Product || other.Locale != d.Locale {
				return fmt.Errorf("%w: missing related document %s", ErrInvalid, target)
			}
		}
		if d.ParentID != "" {
			p, ok := tree[d.ParentID]
			if !ok || p.Product != d.Product || p.Locale != d.Locale {
				return fmt.Errorf("%w: parent of %s", ErrInvalid, id)
			}
		}
		for at := id; at != ""; at = tree[at].ParentID {
			if complete, seen := done[at]; seen {
				if !complete {
					return fmt.Errorf("%w: parent cycle at %s", ErrInvalid, at)
				}
				break
			}
			done[at] = false
		}
		for at := id; at != "" && !done[at]; at = tree[at].ParentID {
			done[at] = true
		}
	}
	return nil
}
