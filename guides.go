package microdocs

import "context"

type Guide struct {
	Key           string            `json:"key"`
	Title         string            `json:"title"`
	Roots         []string          `json:"roots"`
	Landing       string            `json:"landing"`
	Hidden        []string          `json:"hidden,omitempty"`
	GroupLabels   map[string]string `json:"groupLabels,omitempty"`
	ArticleLabels map[string]string `json:"articleLabels,omitempty"`
}

type GuideConfig struct {
	Product  string  `json:"product"`
	Locale   string  `json:"locale"`
	Version  string  `json:"version"`
	Revision int     `json:"revision"`
	Guides   []Guide `json:"guides"`
}

type GuideStore interface {
	Guides(ctx context.Context, product, locale string) ([]GuideConfig, error)
	SaveGuides(ctx context.Context, config GuideConfig) (GuideConfig, error)
}
