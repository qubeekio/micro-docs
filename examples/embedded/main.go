// Command embedded publishes a single Markdown page in a disposable database.
package main

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"

	microdocs "github.com/qubeekio/micro-docs"
)

func main() {
	dsn := os.Getenv("MICRODOCS_EXAMPLE_DSN")
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || !strings.HasSuffix(u.Path, "_example") || u.Query().Has("dbname") || u.Query().Has("database") || u.Query().Has("service") {
		log.Fatal("set MICRODOCS_EXAMPLE_DSN to an empty PostgreSQL database ending in _example")
	}
	if err := run(context.Background(), dsn); err != nil {
		log.Fatal("example failed; check connectivity and use an empty database")
	}
}

func run(ctx context.Context, dsn string) error {
	store, err := microdocs.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer store.Close()
	page, err := store.Save(ctx, microdocs.Document{Product: "atlas", Locale: "en", Slug: "welcome", Title: "Welcome", Markdown: "## First steps\n\nOpen the map."})
	if err != nil {
		return err
	}
	refs := []microdocs.Ref{{ID: page.ID, Revision: page.Revision}}
	if err := store.Validate(ctx, refs); err != nil {
		return err
	}
	if err := store.Publish(ctx, refs); err != nil {
		return err
	}
	live, err := store.Get(ctx, page.ID, false)
	if err != nil {
		return err
	}
	fmt.Printf("%s (revision %d)\n", live.Title, live.Revision)
	return nil
}
