// Copyright (C) 2026 Tizian Bahr
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"
)

func TestLoadConfig(t *testing.T) {
	env := func(vars map[string]string) func(string) string {
		return func(k string) string { return vars[k] }
	}

	cfg, err := loadConfig(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg != (config{":8080", "/srv", "*"}) {
		t.Errorf("defaults %+v", cfg)
	}

	cfg, err = loadConfig(env(map[string]string{"COLLECTOR_ORIGINS": "  https://a.example:9090\n https://b.example "}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.collectorOrigins != "https://a.example:9090 https://b.example" {
		t.Errorf("collectorOrigins %q", cfg.collectorOrigins)
	}

	for _, bad := range []string{"https://a.example; script-src *", "https://a.example, https://b.example", "a\x00b"} {
		if _, err := loadConfig(env(map[string]string{"COLLECTOR_ORIGINS": bad})); err == nil {
			t.Errorf("accepted COLLECTOR_ORIGINS %q", bad)
		}
	}
}
