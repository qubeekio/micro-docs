// Package server runs the Micro Docs HTTP and MCP service.
package server

import (
	"context"

	"github.com/qubeekio/micro-docs/internal/app"
)

// Run starts the public and authenticated endpoints on port 8080 and the
// private preview bridge on loopback. Grants is a JSON array of MCP grants.
// The preview secret must be independent of all MCP tokens. Run is intended
// to own the process: the embedded Micro listeners handle process signals.
func Run(ctx context.Context, dsn, grants, previewSecret, previewURL string) error {
	return app.Run(ctx, dsn, grants, previewSecret, previewURL)
}
