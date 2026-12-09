// Copyright (C) 2026 Tizian Bahr
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadConfig(t *testing.T) {
	env := func(vars map[string]string) func(string) string {
		return func(k string) string { return vars[k] }
	}

	cfg, err := loadConfig(env(nil))
	require.NoError(t, err)
	assert.Equal(t, config{":8080", "/srv", "*"}, cfg)

	cfg, err = loadConfig(env(map[string]string{"COLLECTOR_ORIGINS": "  https://a.example:9090\n https://b.example "}))
	require.NoError(t, err)
	assert.Equal(t, "https://a.example:9090 https://b.example", cfg.collectorOrigins)

	for _, bad := range []string{"https://a.example; script-src *", "https://a.example, https://b.example", "a\x00b"} {
		_, err := loadConfig(env(map[string]string{"COLLECTOR_ORIGINS": bad}))
		assert.Error(t, err, bad)
	}
}
