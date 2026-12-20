package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/qubeekio/micro-docs"
	"github.com/qubeekio/micro-docs/internal/transport"
)

func Run(ctx context.Context, dsn, config, secret, url string) error {
	var grants []struct {
		Token string `json:"token"`
	}
	if dsn == "" || json.Unmarshal([]byte(config), &grants) != nil || len(grants) == 0 || url == "" || len(strings.TrimSpace(secret)) < 32 {
		return errors.New("app: missing DSN, preview URL or distinct credentials")
	}
	for _, g := range grants {
		if strings.TrimSpace(g.Token) == strings.TrimSpace(secret) {
			return errors.New("app: preview and MCP require distinct keys")
		}
	}
	repo, err := microdocs.Open(ctx, dsn)
	// Driver errors can contain credentials and connection parameters.
	if err != nil {
		return errors.New("app: cannot open Micro storage")
	}
	defer repo.Close()
	preview := previewClient{manage: "http://127.0.0.1:18081", public: "http://127.0.0.1:18080", editor: rand.Text() + rand.Text(), destination: url}
	editor, err := transport.AuthenticatedMCP(repo, preview.issue, config)
	if err != nil {
		return errors.New("app: invalid docs MCP access configuration")
	}
	stopped := make(chan error, 1)
	go func() { stopped <- microdocs.RunPreview(dsn, secret, url, rand.Text()+rand.Text(), preview.editor) }()
	if err := preview.ready(ctx, stopped); err != nil {
		return err
	}
	srv := &http.Server{Addr: ":8080", Handler: handler(repo, editor, preview), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		return fmt.Errorf("app: listen: %w", err)
	case <-stopped:
		_ = srv.Close()
		if ctx.Err() == nil {
			return errors.New("app: Micro preview stopped")
		}
		return nil
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			return fmt.Errorf("app: shutdown: %w", err)
		}
		return nil
	}
}
