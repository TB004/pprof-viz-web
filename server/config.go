// Copyright (C) 2026 Tizian Bahr
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"cmp"
	"fmt"
	"strings"
	"unicode"
)

type config struct {
	listenAddress    string // LISTEN_ADDRESS
	siteRoot         string // SITE_ROOT
	collectorOrigins string // COLLECTOR_ORIGINS, space-separated
}

func loadConfig(getenv func(string) string) (config, error) {
	cfg := config{
		listenAddress:    cmp.Or(getenv("LISTEN_ADDRESS"), ":8080"),
		siteRoot:         cmp.Or(getenv("SITE_ROOT"), "/srv"),
		collectorOrigins: cmp.Or(strings.Join(strings.Fields(getenv("COLLECTOR_ORIGINS")), " "), "*"),
	}
	// The origins become one CSP source list; a separator would let them
	// close that directive and start another.
	if strings.ContainsAny(cfg.collectorOrigins, ";,") || strings.ContainsFunc(cfg.collectorOrigins, unicode.IsControl) {
		return config{}, fmt.Errorf("COLLECTOR_ORIGINS must be a space-separated list of origins, got %q", cfg.collectorOrigins)
	}
	return cfg, nil
}
