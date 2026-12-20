package microdocs

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/qubeekio/micro/core"
)

var releaseName = regexp.MustCompile(`^` + component + `\.` + component + `\.` + component + `$`)

func validRelease(r Release) bool {
	if r.Component != "" && !validProduct(r.Component) || r.Product == "frame" && r.Component == "" {
		return false
	}
	if !validProduct(r.Product) || (r.Locale != "en" && r.Locale != "ru") || !releaseName.MatchString(r.Version) || !generationName.MatchString(r.Generation) {
		return false
	}
	if _, err := time.Parse(time.DateOnly, r.Date); err != nil {
		return false
	}
	if !utf8.ValidString(r.Title) || strings.TrimSpace(r.Title) == "" || !utf8.ValidString(r.Migration) || len(r.Changes) == 0 || len(r.Changes) > 100 {
		return false
	}
	for _, change := range r.Changes {
		switch change.Kind {
		case "added", "changed", "fixed", "removed", "breaking", "security":
		default:
			return false
		}
		if !utf8.ValidString(change.Text) || strings.TrimSpace(change.Text) == "" || change.Slug != "" && (len(change.Slug) > 100 || !segment.MatchString(change.Slug)) {
			return false
		}
	}
	return true
}

func decodeRelease(record core.Record) (Release, error) {
	raw, _ := record.Data["notes"].(string)
	var r Release
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return Release{}, fmt.Errorf("microdocs: decode release: %w", err)
	}
	r.ID, r.Revision = key(record.ID), int(record.Revision)
	// Frame's original unqualified entries were exclusively UI releases.
	if r.Product == "frame" && r.Component == "" {
		r.Component = "ui"
		r.Title = strings.TrimPrefix(r.Title, "Frame UI · ")
	}
	return r, nil
}

// SaveRelease stores private notes separately so their size does not count
// against the shared publication manifest.
func (s *Store) SaveRelease(ctx context.Context, r Release) (Release, error) {
	if !validRelease(r) {
		return Release{}, ErrInvalid
	}
	_, snap, err := current(ctx, s.runtime.Trusted())
	if err != nil {
		return Release{}, err
	}
	if _, _, err = snap.pins(r.Product, r.Generation); err != nil {
		return Release{}, ErrInvalid
	}
	m := core.Mutation{Actor: actor, Collection: releases, Action: "create"}
	if r.ID != "" {
		id, err := parseID(r.ID)
		if err != nil {
			return Release{}, err
		}
		if r.Revision <= 0 {
			return Release{}, ErrConflict
		}
		m.Action, m.ID, m.Revision = "patch", id, int64(r.Revision)
	} else if r.Revision != 0 {
		return Release{}, ErrInvalid
	}
	r.ID, r.Revision = "", 0
	raw, err := json.Marshal(r)
	if err != nil {
		return Release{}, fmt.Errorf("microdocs: encode release: %w", err)
	}
	route := r.Locale + "/" + r.Product + "/"
	// Preserve the existing unique keys so a reimport updates the same record.
	if r.Component != "" && !(r.Product == "frame" && r.Component == "ui") {
		route += r.Component + "/"
	}
	m.Data = core.Data{"route": route + r.Version, "product": r.Product, "language": r.Locale, "notes": string(raw)}
	record, err := s.runtime.Write(ctx, m)
	if err != nil {
		return Release{}, storeError("save release", err)
	}
	return decodeRelease(record)
}

// PublishRelease advances a single revision under the same CAS as its articles.
func (s *Store) PublishRelease(ctx context.Context, product string, ref Ref) error {
	id, err := parseID(ref.ID)
	if err != nil || ref.Revision <= 0 || !validProduct(product) {
		return ErrInvalid
	}
	v := s.runtime.Trusted()
	record, snap, err := current(ctx, v)
	if err != nil {
		return err
	}
	head, err := v.Get(ctx, releases, id)
	if err != nil {
		return storeError("read release", err)
	}
	if head.Data["product"] != product {
		return ErrInvalid
	}
	if int(head.Revision) != ref.Revision {
		return ErrConflict
	}
	if snap.Releases == nil {
		snap.Releases = make(map[string]int)
	}
	snap.Releases[ref.ID] = ref.Revision
	snap.selectedRelease = id
	return s.commit(ctx, record, snap)
}

// Releases reads either private heads or pinned releases, never a mixture.
func (s *Store) Releases(ctx context.Context, product, locale string, drafts bool) ([]Release, error) {
	out := make([]Release, 0)
	err := s.runtime.Trusted().View(ctx, func(v *core.TrustedView) error {
		var pins map[string]int
		if !drafts {
			_, snap, err := current(ctx, v)
			if err != nil {
				return err
			}
			pins = snap.Releases
			if len(pins) == 0 {
				return nil
			}
		}
		return scanRecords(ctx, v, releases, pins, func(record core.Record) error {
			if product != "" && record.Data["product"] != product || locale != "" && record.Data["language"] != locale {
				return nil
			}
			r, err := decodeRelease(record)
			if err != nil {
				return err
			}
			out = append(out, r)
			return nil
		})
	})
	if err != nil {
		return nil, storeError("list releases", err)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date > out[j].Date })
	return out, nil
}

func (s *Store) checkReleases(ctx context.Context, v *core.TrustedReader, snap snapshot, tree map[string]Document) error {
	if len(snap.Releases) == 0 {
		return nil
	}
	live := make(map[string]bool, len(tree))
	for _, d := range tree {
		live[route(d)] = true
	}
	return scanRecords(ctx, v, releases, snap.Releases, func(record core.Record) error {
		r, err := decodeRelease(record)
		if err != nil {
			return err
		}
		if r.Generation == "" {
			return ErrInvalid
		}
		pins, _, err := snap.pins(r.Product, r.Generation)
		if err != nil {
			return ErrInvalid
		}
		routes := live
		list := snap.Generations[r.Product]
		if list[len(list)-1].Name != r.Generation {
			// Neither an archived tree nor an already pinned release can change.
			if record.ID != snap.selectedRelease {
				return nil
			}
			routes = make(map[string]bool)
			if err := s.scan(ctx, v, pins, func(d Document) { routes[route(d)] = true }); err != nil {
				return err
			}
		}
		for _, change := range r.Changes {
			if change.Slug != "" && !routes[r.Locale+"/"+r.Product+"/"+change.Slug] {
				return fmt.Errorf("%w: release article %s", ErrInvalid, change.Slug)
			}
		}
		return nil
	})
}
