package microdocs

import "context"

type Version struct {
	Product string `json:"product"`
	Version string `json:"version"`
	Current bool   `json:"current"`
}
type Change struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	Slug string `json:"slug,omitempty"`
}
type Release struct {
	Component  string   `json:"component,omitempty" jsonschema:"Component stream, e.g. php or ui. Required for Frame."`
	ID         string   `json:"id,omitempty"`
	Revision   int      `json:"revision,omitempty"`
	Product    string   `json:"product"`
	Locale     string   `json:"locale"`
	Version    string   `json:"version"`
	Generation string   `json:"generation"`
	Date       string   `json:"date"`
	Title      string   `json:"title"`
	Changes    []Change `json:"changes"`
	Migration  string   `json:"migration,omitempty"`
}
type Catalog interface {
	Versions(ctx context.Context, product string) ([]Version, error)
	CreateVersion(ctx context.Context, product, version string) (Version, error)
	GetVersion(ctx context.Context, id, version string) (Document, error)
	Releases(ctx context.Context, product, locale string, drafts bool) ([]Release, error)
	SaveRelease(ctx context.Context, release Release) (Release, error)
	PublishRelease(ctx context.Context, product string, ref Ref) error
}
