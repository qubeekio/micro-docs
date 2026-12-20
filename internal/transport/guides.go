package transport

import (
	"context"

	"github.com/qubeekio/micro-docs"
)

type guideFilter struct {
	Product string `json:"product"`
	Locale  string `json:"locale"`
	Version string `json:"version,omitempty"`
}
type guideList struct {
	Configs []microdocs.GuideConfig `json:"configs"`
}

func (a api) registerGuides(store microdocs.GuideStore) {
	tool(a, docsRead, "list_guides", "Read ordered guide tabs and section labels by product, locale and optional documentation generation.", true, func(ctx context.Context, in guideFilter) (guideList, error) {
		if !a.productAllowed(in.Product) {
			return guideList{}, microdocs.ErrNotFound
		}
		if in.Locale != "ru" && in.Locale != "en" {
			return guideList{}, microdocs.ErrInvalid
		}
		rows, err := store.Guides(ctx, in.Product, in.Locale)
		out := guideList{Configs: []microdocs.GuideConfig{}}
		for _, row := range rows {
			if row.Product == in.Product && row.Locale == in.Locale && (in.Version == "" || row.Version == in.Version) {
				out.Configs = append(out.Configs, row)
			}
		}
		return out, err
	})
	// This replaces live navigation, not a document draft. Require both grants.
	if !a.user.has(docsPublish) {
		return
	}
	tool(a, versionsManage, "save_guides", "Publish ordered tabs for one product, locale and generation. Use revision 0 for initial setup, otherwise the revision from list_guides. Roots, landing, hidden group indexes and label keys are document slugs. Reorder roots here and use move_page to reparent articles.", false, func(ctx context.Context, in microdocs.GuideConfig) (microdocs.GuideConfig, error) {
		if !a.productAllowed(in.Product) {
			return microdocs.GuideConfig{}, microdocs.ErrNotFound
		}
		return store.SaveGuides(ctx, in)
	})
}
