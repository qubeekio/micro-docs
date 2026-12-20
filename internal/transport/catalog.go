package transport

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/qubeekio/micro-docs"
)

type productInput struct {
	Product string `json:"product"`
}
type generationInput struct {
	Product string `json:"product"`
	Version string `json:"version" jsonschema:"Documentation generation such as 1.0"`
}
type versions struct {
	Versions []microdocs.Version `json:"versions"`
}
type releaseInput struct {
	Component string `json:"component,omitempty"`
	Product   string `json:"product"`
	Locale    string `json:"locale"`
	Version   string `json:"version,omitempty" jsonschema:"Exact release such as 1.2.3"`
}
type releaseRange struct {
	Component string `json:"component,omitempty"`
	Product   string `json:"product"`
	Locale    string `json:"locale"`
	From      string `json:"from"`
	To        string `json:"to"`
}
type releaseRef struct {
	Product string `json:"product"`
	microdocs.Ref
}
type releases struct {
	Releases []microdocs.Release `json:"releases"`
}

func (a api) productAllowed(product string) bool {
	return len(product) <= 100 && productName.MatchString(product) && a.user.allows(product)
}

func (a api) registerCatalog() {
	tool(a, docsRead, "list_versions", "List published documentation generations for a product.", true, func(ctx context.Context, in productInput) (versions, error) {
		if !a.productAllowed(in.Product) {
			return versions{}, microdocs.ErrNotFound
		}
		list, err := a.catalog.Versions(ctx, in.Product)
		out := versions{[]microdocs.Version{}}
		for _, v := range list {
			if v.Product == in.Product {
				out.Versions = append(out.Versions, v)
			}
		}
		return out, err
	})
	tool(a, versionsManage, "create_version", "Freeze the previous published generation and start a new one without publishing drafts.", false, func(ctx context.Context, in generationInput) (microdocs.Version, error) {
		if !a.productAllowed(in.Product) {
			return microdocs.Version{}, microdocs.ErrNotFound
		}
		return a.catalog.CreateVersion(ctx, in.Product, in.Version)
	})
	for _, entry := range []struct{ name, description string }{
		{"list_releases", "List releases for a product and locale."},
		{"get_changelog", "Read release notes, optionally for an exact release."},
		{"get_breaking_changes", "Return only breaking changes, optionally for an exact release."},
		{"get_migration_guide", "Find releases containing migration instructions, optionally for an exact release."},
	} {
		tool(a, docsRead, entry.name, entry.description, true, func(ctx context.Context, in releaseInput) (releases, error) {
			out, err := a.releaseList(ctx, in)
			if err != nil {
				return releases{}, err
			}
			switch entry.name {
			case "get_breaking_changes":
				for i, r := range out.Releases {
					out.Releases[i].Changes = slices.DeleteFunc(slices.Clone(r.Changes), func(c microdocs.Change) bool { return c.Kind != "breaking" })
				}
				out.Releases = slices.DeleteFunc(out.Releases, func(r microdocs.Release) bool { return len(r.Changes) == 0 })
			case "get_migration_guide":
				out.Releases = slices.DeleteFunc(out.Releases, func(r microdocs.Release) bool { return strings.TrimSpace(r.Migration) == "" })
			}
			return out, nil
		})
	}
	tool(a, docsRead, "get_changes_between", "Return changes after from through to (both in major.minor.patch format).", true, func(ctx context.Context, in releaseRange) (releases, error) {
		from, to := releaseNumber(in.From), releaseNumber(in.To)
		if from == nil || to == nil || slices.Compare(from, to) >= 0 {
			return releases{}, microdocs.ErrInvalid
		}
		out, err := a.releaseList(ctx, releaseInput{Product: in.Product, Locale: in.Locale, Component: in.Component})
		if err != nil {
			return releases{}, err
		}
		out.Releases = slices.DeleteFunc(out.Releases, func(r microdocs.Release) bool {
			n := releaseNumber(r.Version)
			return slices.Compare(n, from) <= 0 || slices.Compare(n, to) > 0
		})
		return out, nil
	})
	tool(a, releasesWrite, "save_release", "Create draft notes or replace a draft by ID and revision. Use YYYY-MM-DD, version 1.2.3 and generation 1.0.", false, func(ctx context.Context, in microdocs.Release) (microdocs.Release, error) {
		if !a.productAllowed(in.Product) {
			return microdocs.Release{}, microdocs.ErrNotFound
		}
		if in.ID != "" {
			if err := a.checkRelease(ctx, in.Product, microdocs.Ref{ID: in.ID, Revision: in.Revision}); err != nil {
				return microdocs.Release{}, err
			}
		} else if in.Revision != 0 {
			return microdocs.Release{}, microdocs.ErrInvalid
		}
		return a.catalog.SaveRelease(ctx, in)
	})
	tool(a, releasesPublish, "publish_release", "Publish a specific draft release revision for a product.", false, func(ctx context.Context, in releaseRef) (releaseRef, error) {
		if err := a.checkRelease(ctx, in.Product, in.Ref); err != nil {
			return releaseRef{}, err
		}
		return in, a.catalog.PublishRelease(ctx, in.Product, in.Ref)
	})
}

func (a api) releaseList(ctx context.Context, in releaseInput) (releases, error) {
	if !a.productAllowed(in.Product) {
		return releases{}, microdocs.ErrNotFound
	}
	if in.Component != "" && (len(in.Component) > 100 || !productName.MatchString(in.Component)) || in.Locale != "en" && in.Locale != "ru" || in.Version != "" && releaseNumber(in.Version) == nil {
		return releases{}, microdocs.ErrInvalid
	}
	list, err := a.catalog.Releases(ctx, in.Product, in.Locale, a.user.has(releasesWrite) || a.user.has(releasesPublish))
	if err != nil {
		return releases{}, err
	}
	out := releases{[]microdocs.Release{}}
	for _, r := range list {
		if r.Product == in.Product && r.Locale == in.Locale && (in.Version == "" || r.Version == in.Version) && (in.Component == "" || r.Component == in.Component) {
			out.Releases = append(out.Releases, r)
		}
	}
	return out, nil
}

func (a api) checkRelease(ctx context.Context, product string, ref microdocs.Ref) error {
	if !a.productAllowed(product) {
		return microdocs.ErrNotFound
	}
	if strings.TrimSpace(ref.ID) == "" || ref.Revision <= 0 {
		return microdocs.ErrInvalid
	}
	list, err := a.catalog.Releases(ctx, product, "", true)
	if err != nil {
		return err
	}
	for _, r := range list {
		if r.Product == product && r.ID == ref.ID {
			if r.Revision != ref.Revision {
				return microdocs.ErrConflict
			}
			return nil
		}
	}
	return microdocs.ErrNotFound
}

func releaseNumber(s string) []int {
	parts := strings.SplitN(s, ".", 4)
	if len(parts) != 3 {
		return nil
	}
	out := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || len(p) > 9 || strconv.Itoa(n) != p {
			return nil
		}
		out[i] = n
	}
	return out
}
