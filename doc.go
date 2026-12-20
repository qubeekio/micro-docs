// Package microdocs stores versioned Markdown documentation, guide navigation
// and release notes in a dedicated PostgreSQL database backed by Micro Core.
// Store methods are trusted operations: callers must authorize the requested
// product and distinguish draft reads from public reads. The server subpackage
// provides the HTTP and MCP service for deployments that need those boundaries.
package microdocs
