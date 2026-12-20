package microdocs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// Open opens a dedicated PostgreSQL database without exposing Micro HTTP routes.
func Open(ctx context.Context, dsn string) (*Store, error) {
	return open(ctx, "postgres", dsn)
}

func open(ctx context.Context, driver, dsn string) (*Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(dsn) == "" {
		return nil, fmt.Errorf("microdocs: missing DSN")
	}
	// Micro loads manifests from a directory only during initialization.
	dir, err := os.MkdirTemp("", "microdocs-")
	if err != nil {
		return nil, fmt.Errorf("microdocs: prepare schema: %w", err)
	}
	defer os.RemoveAll(dir)
	if err := installSchema(dir); err != nil {
		return nil, err
	}
	s := new(Store)
	rt, err := core.OpenWith(&core.Config{SchemaDir: dir, DBDriver: driver, DBDSN: dsn}, core.WithPolicy(s.policy))
	if err != nil {
		return nil, fmt.Errorf("microdocs: open: %w", err)
	}
	s.runtime = rt
	s.schema = rt.Schema()
	if err := ctx.Err(); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func installSchema(dir string) error {
	for name, schema := range map[string]string{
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
	} {
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(schema), 0600); err != nil {
			return fmt.Errorf("microdocs: install schema: %w", err)
		}
	}
	return nil
}

// RunPreview uses Micro's own signing, projection and expiry checks. Only the
// loopback bridge can access its management listener; writes are disabled.
func RunPreview(dsn, secret, url, admin, editor string) error {
	dir, err := os.MkdirTemp("", "microdocs-preview-")
	if err != nil {
		return fmt.Errorf("microdocs: preview: %w", err)
	}
	defer os.RemoveAll(dir)
	if err := installSchema(dir); err != nil {
		return err
	}
	return core.Run(&core.Config{SchemaDir: dir, DataDir: dir, DBDriver: "postgres", DBDSN: dsn, PublicEnabled: true, ManageEnabled: true, PublicAddr: "127.0.0.1:18080", ManageAddr: "127.0.0.1:18081", PreviewSecret: secret, PreviewURL: url, Token: admin, EditorToken: editor}, core.Extension{BeforeWrite: func(context.Context, core.Mutation) error { return core.ErrForbidden }})
}

// Close releases the embedded runtime's connection pool.
func (s *Store) Close() { _ = s.runtime.Close() }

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
