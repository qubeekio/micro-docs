package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/qubeekio/micro-docs/server"
)

func main() {
	var level slog.Level
	if err := level.UnmarshalText([]byte(os.Getenv("LOG_LEVEL"))); err != nil {
		level = slog.LevelInfo
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := server.Run(ctx, os.Getenv("DOCS_DSN"), os.Getenv("DOCS_MCP_TOKENS"), os.Getenv("APP_PREVIEW_SECRET"), os.Getenv("APP_PREVIEW_URL")); err != nil {
		log.Error("docs server stopped", "reason", err.Error())
		os.Exit(1)
	}
}
