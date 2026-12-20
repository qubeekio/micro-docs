package microdocs

import (
	"context"
	"errors"
)

var (
	ErrConflict = errors.New("microdocs: revision conflict")
	ErrNotFound = errors.New("microdocs: not found")
	ErrInvalid  = errors.New("microdocs: invalid document")
)

type Document struct {
	ID          string   `json:"id"`
	Product     string   `json:"product"`
	Locale      string   `json:"locale"`
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Markdown    string   `json:"markdown"`
	ParentID    string   `json:"parentId,omitempty"`
	RelatedIDs  []string `json:"relatedIds,omitempty"`
	Revision    int      `json:"revision"`
	Order       int      `json:"order,omitempty"`
	Release     string   `json:"release,omitempty"`
	PublishedAt string   `json:"publishedAt,omitempty"`
}
type Ref struct {
	ID       string `json:"id"`
	Revision int    `json:"revision"`
}
type Filter struct{ Locale, Product, Slug, Query, Version string }

type Repository interface {
	List(ctx context.Context, filter Filter, drafts bool) ([]Document, error)
	Get(ctx context.Context, id string, drafts bool) (Document, error)
	// Save creates on empty ID and zero revision; otherwise revision must match the current draft.
	Save(ctx context.Context, d Document) (Document, error)
	History(ctx context.Context, id string) ([]Document, error)
	Validate(ctx context.Context, refs []Ref) error
	Publish(ctx context.Context, refs []Ref) error
}
