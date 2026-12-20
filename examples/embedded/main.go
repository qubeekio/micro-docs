// Command embedded publishes a single Markdown page in a disposable SQLite database.
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	microdocs "github.com/qubeekio/micro-docs"
	"github.com/qubeekio/micro/core"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	dir, err := os.MkdirTemp("", "microdocs-example-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	rt, err := core.OpenWith(&core.Config{SchemaDir: dir, DataDir: dir}, microdocs.Extension())
	if err != nil {
		return err
	}
	defer rt.Close()
	store := microdocs.Bind(rt)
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
