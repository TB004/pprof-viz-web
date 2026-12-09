// Copyright (C) 2026 Tizian Bahr
// SPDX-License-Identifier: GPL-3.0-or-later

// Command pprof-viz-web serves the static build over plain HTTP, meant to sit
// behind a TLS-terminating proxy. See config.go for the environment it reads.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pprof-viz-web:", err)
		os.Exit(2)
	}

	if len(os.Args) > 1 {
		if os.Args[1] != "healthcheck" || len(os.Args) > 2 {
			fmt.Fprintln(os.Stderr, "usage: pprof-viz-web [healthcheck]")
			os.Exit(2)
		}
		if err := healthcheck(cfg.listenAddress); err != nil {
			fmt.Fprintln(os.Stderr, "pprof-viz-web: healthcheck:", err)
			os.Exit(1)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cfg); err != nil {
		slog.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config) error {
	s, err := loadSite(os.DirFS(cfg.siteRoot))
	if err != nil {
		return fmt.Errorf("loading %s: %w", cfg.siteRoot, err)
	}

	ln, err := net.Listen("tcp", cfg.listenAddress)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           newHandler(s, contentSecurityPolicy(cfg.collectorOrigins)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	slog.Info("serving", "address", ln.Addr().String(), "root", cfg.siteRoot, "files", len(s))

	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
