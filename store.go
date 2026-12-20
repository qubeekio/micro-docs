package microdocs

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/qubeekio/micro/core"
)

const (
	documents    = "documents"
	publications = "publications"
	releases     = "releases"
	actor        = "microdocs"
)

// Store keeps both working copies and publication pointers behind a trusted runtime.
type Store struct {
	runtime *core.Runtime
	schema  core.Schema
}

var _ Repository = (*Store)(nil)

// Extension contributes documentation to the host's runtime and listeners.
// Host editors can edit all products. Only host administrators can publish.
func Extension() core.Option { return extension(mount) }

// ExtensionForProducts limits editor and administrator access to explicit product lists.
// An empty list grants no access. Published pages remain public.
func ExtensionForProducts(editorProducts, adminProducts []string) core.Option {
	return extension(mountForProducts(editorProducts, adminProducts))
}

func extension(register func(*core.Runtime, core.Routes) error) core.Option {
	schema, err := core.ValidateModule(manifests)
	if err != nil {
		return core.WithModule(core.Module{})
	}
	checks := &Store{schema: schema}
	return core.WithModule(core.Module{Collections: manifests, Policy: checks.policy, Mount: register})
}

// Bind returns a trusted document store for a runtime opened with Extension.
// The caller owns the runtime and is responsible for closing it.
func Bind(rt *core.Runtime) *Store { return &Store{runtime: rt, schema: rt.Schema()} }

var manifests = map[string]string{
	documents: `name: documents
fields:
  route: {type: string, required: true, unique: true}
  product: {type: string, required: true}
  language: {type: string, required: true}
  slug: {type: string, required: true}
  title: {type: string, required: true}
  body: {type: markdown, required: true}
  release: {type: string}
  position: {type: integer}
  parent: {type: relation, collection: documents}
  related: {type: relation, collection: documents, multiple: true}
`,
	releases: `name: releases
fields:
  route: {type: string, required: true, unique: true, private: true}
  product: {type: string, required: true, private: true}
  language: {type: string, required: true, private: true}
  notes: {type: string, required: true, private: true}
`,
	publications: `name: publications
singleton: true
fields:
  snapshot: {type: string, required: true, private: true}
  selected: {type: relation, collection: documents, multiple: true, private: true}
  selected_release: {type: relation, collection: releases, private: true}
`,
}

func storeError(op string, err error) error {
	switch {
	case errors.Is(err, core.ErrConflict):
		err = ErrConflict
	case errors.Is(err, core.ErrInvalid):
		err = ErrInvalid
	case errors.Is(err, core.ErrNotFound):
		err = ErrNotFound
	}
	return fmt.Errorf("microdocs: %s: %w", op, err)
}

func key(n int64) string { return strconv.FormatInt(n, 10) }
func parseID(id string) (int64, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 || key(n) != id {
		return 0, fmt.Errorf("%w: id", ErrInvalid)
	}
	return n, nil
}

var segment = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func route(d Document) string { return d.Locale + "/" + d.Product + "/" + d.Slug }

// Save uses Micro's revision guard, including across independent processes.
func (s *Store) Save(ctx context.Context, d Document) (Document, error) {
	if (d.Locale != "ru" && d.Locale != "en") ||
		len(d.Product) > 100 || !segment.MatchString(d.Product) ||
		d.Slug == "changelog" || len(d.Slug) > 100 || !segment.MatchString(d.Slug) ||
		!utf8.ValidString(d.Release) || strings.IndexFunc(d.Release, unicode.IsControl) >= 0 ||
		!utf8.ValidString(d.Title) || !utf8.ValidString(d.Markdown) || len(d.RelatedIDs) > 100 {
		return Document{}, ErrInvalid
	}
	m := core.Mutation{Actor: actor, Action: "create", Collection: documents}
	if d.ID != "" {
		id, err := parseID(d.ID)
		if err != nil {
			return Document{}, err
		}
		if d.Revision <= 0 {
			return Document{}, ErrConflict
		}
		m.Action, m.ID, m.Revision = "patch", id, int64(d.Revision)
	} else if d.Revision != 0 {
		return Document{}, ErrInvalid
	}
	var parent any
	if d.ParentID != "" {
		id, err := parseID(d.ParentID)
		if err != nil || d.ID == d.ParentID {
			return Document{}, fmt.Errorf("%w: parent", ErrInvalid)
		}
		parent = id
	}
	related := make([]int64, 0, len(d.RelatedIDs))
	for _, v := range d.RelatedIDs {
		id, err := parseID(v)
		if err != nil || v == d.ID {
			return Document{}, fmt.Errorf("%w: related", ErrInvalid)
		}
		related = append(related, id)
	}
	m.Data = core.Data{
		"route": route(d), "language": d.Locale, "product": d.Product, "slug": d.Slug,
		"title": d.Title, "body": d.Markdown, "release": d.Release, "position": d.Order,
		"parent": parent, "related": related,
	}
	r, err := s.runtime.Write(ctx, m)
	if err != nil {
		return Document{}, storeError("save", err)
	}
	return s.document(r)
}

func (s *Store) document(r core.Record) (Document, error) {
	value := func(k string) string { v, _ := r.Data[k].(string); return v }
	d := Document{
		ID: key(r.ID), Revision: int(r.Revision), Locale: value("language"),
		Product: value("product"), Slug: value("slug"), Title: value("title"),
		Markdown: value("body"), Release: value("release"),
	}
	switch n := r.Data["position"].(type) {
	case int:
		d.Order = n
	case float64:
		d.Order = int(n)
	}
	fields := s.schema[documents].Fields
	parents, err := fields["parent"].RelationIDs(r.Data["parent"])
	if err != nil {
		return Document{}, storeError("decode parent", err)
	}
	if len(parents) > 0 {
		d.ParentID = key(parents[0])
	}
	ids, err := fields["related"].RelationIDs(r.Data["related"])
	if err != nil {
		return Document{}, storeError("decode related", err)
	}
	for _, id := range ids {
		d.RelatedIDs = append(d.RelatedIDs, key(id))
	}
	return d, nil
}

// History returns all working revisions, newest first.
func (s *Store) History(ctx context.Context, id string) ([]Document, error) {
	n, err := parseID(id)
	if err != nil {
		return nil, err
	}
	var docs []Document
	opts := core.HistoryOptions{Limit: 100}
	for {
		page, err := s.runtime.Trusted().History(ctx, documents, n, opts)
		if err != nil {
			return nil, storeError("history", err)
		}
		for _, entry := range page.Items {
			d, err := s.document(entry.Record)
			if err != nil {
				return nil, err
			}
			docs = append(docs, d)
		}
		if page.Next == 0 {
			break
		}
		opts.Before = page.Next
	}
	if len(docs) == 0 {
		return nil, ErrNotFound
	}
	return docs, nil
}
