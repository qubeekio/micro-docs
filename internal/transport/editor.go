package transport

import (
	"context"
	"strings"

	"github.com/qubeekio/micro-docs"
)

type newPage struct {
	Product    string   `json:"product"`
	Locale     string   `json:"locale"`
	Slug       string   `json:"slug"`
	Title      string   `json:"title"`
	Markdown   string   `json:"markdown"`
	ParentID   string   `json:"parentId,omitempty"`
	RelatedIDs []string `json:"relatedIds,omitempty"`
	Release    string   `json:"release,omitempty"`
	Order      int      `json:"order,omitempty"`
}

type move struct {
	microdocs.Ref
	ParentID string `json:"parentId" jsonschema:"New parent ID or an empty string to move to root"`
}
type rollback struct {
	microdocs.Ref
	TargetRevision int `json:"targetRevision" jsonschema:"Historical revision to restore as a new draft"`
}
type batch struct {
	Refs []microdocs.Ref `json:"refs" jsonschema:"Non-empty set of distinct page IDs and revisions"`
}
type removal struct {
	Product string `json:"product"`
	batch
}
type retirer interface {
	Retire(context.Context, string, []microdocs.Ref) error
}

func (a api) current(ctx context.Context, ref microdocs.Ref, drafts bool) (microdocs.Document, error) {
	if ref.Revision <= 0 || strings.TrimSpace(ref.ID) == "" {
		return microdocs.Document{}, microdocs.ErrInvalid
	}
	d, err := a.get(ctx, ref.ID, "", drafts)
	if err != nil {
		return microdocs.Document{}, err
	}
	if d.Revision != ref.Revision {
		return microdocs.Document{}, microdocs.ErrConflict
	}
	return d, nil
}

func (a api) checkLinks(ctx context.Context, d microdocs.Document) error {
	if len(d.RelatedIDs) > 100 {
		return microdocs.ErrInvalid
	}
	if d.ParentID != "" {
		parent, err := a.get(ctx, d.ParentID, "", true)
		if err != nil {
			return err
		}
		if parent.ID == d.ID || parent.Product != d.Product || parent.Locale != d.Locale {
			return microdocs.ErrInvalid
		}
	}
	for _, id := range d.RelatedIDs {
		if id == d.ID {
			return microdocs.ErrInvalid
		}
		if _, err := a.get(ctx, id, "", true); err != nil {
			return err
		}
	}
	return nil
}

func (a api) save(ctx context.Context, d microdocs.Document) (microdocs.Document, error) {
	if !a.user.allows(d.Product) {
		return microdocs.Document{}, microdocs.ErrNotFound
	}
	if err := a.checkLinks(ctx, d); err != nil {
		return microdocs.Document{}, err
	}
	d.PublishedAt = ""
	return a.repo.Save(ctx, d)
}

func (a api) checkBatch(ctx context.Context, b batch, retireProduct string) error {
	if len(b.Refs) == 0 || len(b.Refs) > 100 {
		return microdocs.ErrInvalid
	}
	seen := make(map[string]bool, len(b.Refs))
	for _, ref := range b.Refs {
		if seen[ref.ID] {
			return microdocs.ErrInvalid
		}
		seen[ref.ID] = true
		d, err := a.current(ctx, ref, retireProduct == "")
		if err != nil {
			return err
		}
		if retireProduct != "" {
			if d.Product != retireProduct {
				return microdocs.ErrNotFound
			}
		} else if err := a.checkLinks(ctx, d); err != nil {
			return err
		}
	}
	return nil
}

func (a api) registerEditor(issue IssuePreview) {
	tool(a, docsWrite, "create_page", "Create a new draft without publishing it.", false, func(ctx context.Context, in newPage) (microdocs.Document, error) {
		return a.save(ctx, microdocs.Document{Product: in.Product, Locale: in.Locale, Slug: in.Slug, Title: in.Title, Markdown: in.Markdown, ParentID: in.ParentID, RelatedIDs: in.RelatedIDs, Release: in.Release, Order: in.Order})
	})
	tool(a, docsWrite, "update_page", "Replace a draft using its current revision. Omitted links are cleared; omitted release is preserved.", false, func(ctx context.Context, in microdocs.Document) (microdocs.Document, error) {
		current, err := a.current(ctx, microdocs.Ref{ID: in.ID, Revision: in.Revision}, true)
		if err != nil {
			return microdocs.Document{}, err
		}
		if in.Product != current.Product || in.PublishedAt != "" {
			return microdocs.Document{}, microdocs.ErrInvalid
		}
		if in.Release == "" {
			in.Release = current.Release
		}
		return a.save(ctx, in)
	})
	tool(a, docsWrite, "move_page", "Reparent a draft using its current revision.", false, func(ctx context.Context, in move) (microdocs.Document, error) {
		d, err := a.current(ctx, in.Ref, true)
		if err != nil {
			return microdocs.Document{}, err
		}
		d.ParentID = in.ParentID
		return a.save(ctx, d)
	})
	tool(a, docsWrite, "page_history", "Read saved revisions of one page.", true, func(ctx context.Context, in pageID) (pages, error) {
		current, err := a.get(ctx, in.ID, "", true)
		if err != nil {
			return pages{}, err
		}
		history, err := a.repo.History(ctx, in.ID)
		if err != nil {
			return pages{}, err
		}
		out := make([]microdocs.Document, 0, len(history))
		known := make(map[string]bool)
		for _, d := range history {
			if d.ID == in.ID && d.Product == current.Product {
				out = append(out, a.visibleLinks(ctx, d, "", known))
			}
		}
		return pages{out}, nil
	})
	tool(a, docsWrite, "rollback_page", "Restore a historical revision as a new draft. Supply the current revision for conflict detection.", false, func(ctx context.Context, in rollback) (microdocs.Document, error) {
		if in.TargetRevision <= 0 {
			return microdocs.Document{}, microdocs.ErrInvalid
		}
		current, err := a.current(ctx, in.Ref, true)
		if err != nil {
			return microdocs.Document{}, err
		}
		history, err := a.repo.History(ctx, in.ID)
		if err != nil {
			return microdocs.Document{}, err
		}
		for _, d := range history {
			if d.ID == in.ID && d.Revision == in.TargetRevision && d.Product == current.Product {
				d.Revision = in.Revision
				return a.save(ctx, d)
			}
		}
		return microdocs.Document{}, microdocs.ErrNotFound
	})
	tool(a, docsWrite, "validate_pages", "Check a proposed publication set without publishing.", true, func(ctx context.Context, in batch) (batch, error) {
		if err := a.checkBatch(ctx, in, ""); err != nil {
			return batch{}, err
		}
		return in, a.repo.Validate(ctx, in.Refs)
	})
	tool(a, docsPublish, "publish_pages", "Atomically publish all requested draft revisions or none on conflict.", false, func(ctx context.Context, in batch) (batch, error) {
		if err := a.checkBatch(ctx, in, ""); err != nil {
			return batch{}, err
		}
		return in, a.repo.Publish(ctx, in.Refs)
	})
	if r, ok := a.repo.(retirer); ok {
		tool(a, docsPublish, "retire_pages", "Unpublish the specified published revisions without deleting their drafts.", false, func(ctx context.Context, in removal) (batch, error) {
			if !a.user.allows(in.Product) {
				return batch{}, microdocs.ErrNotFound
			}
			if err := a.checkBatch(ctx, in.batch, in.Product); err != nil {
				return batch{}, err
			}
			return in.batch, r.Retire(ctx, in.Product, in.Refs)
		})
	}
	if issue != nil {
		tool(a, docsWrite, "content_preview", "Create a read-only link to one draft revision for 30 minutes. Only share it with the intended reviewer.", false, func(ctx context.Context, ref microdocs.Ref) (PreviewLink, error) {
			d, err := a.current(ctx, ref, true)
			if err != nil {
				return PreviewLink{}, err
			}
			if err := a.checkLinks(ctx, d); err != nil {
				return PreviewLink{}, err
			}
			return issue(ctx, ref)
		})
	}
}
