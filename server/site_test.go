// Copyright (C) 2026 Tizian Bahr
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	indexHTML = "<!doctype html><title>index</title>" + strings.Repeat("<p>index</p>", 100)
	gcHTML    = "<!doctype html><title>gc</title>" + strings.Repeat("<p>gc</p>", 100)
	chunkJS   = strings.Repeat("export const x = 1;\n", 100)
)

func testSite(t *testing.T) site {
	t.Helper()
	s, err := loadSite(fstest.MapFS{
		"index.html":                        {Data: []byte(indexHTML)},
		"gc.html":                           {Data: []byte(gcHTML)},
		"docs/index.html":                   {Data: []byte("docs")},
		"_app/immutable/chunks/a1b2.js":     {Data: []byte(chunkJS)},
		"_app/version.json":                 {Data: []byte(`{"version":"1"}`)},
		"icons/icon-32.png":                 {Data: []byte("\x89PNG\r\n\x1a\n")},
		"manifest.webmanifest":              {Data: []byte(`{}`)},
		"_app/immutable/assets/zstd.wasm":   {Data: []byte("\x00asm" + strings.Repeat("\x00", 1024))},
		"_app/immutable/assets/geist.woff2": {Data: []byte("wOF2")},
		".hidden":                           {Data: []byte("secret")},
	})
	require.NoError(t, err)
	return s
}

func TestLookup(t *testing.T) {
	s := testSite(t)
	tests := []struct {
		path string
		want string // the body served, or "" for none
	}{
		{"/", indexHTML},
		{"/index.html", indexHTML},
		{"/gc", gcHTML},
		{"/gc/", gcHTML},
		{"/gc.html", gcHTML},
		{"/docs", "docs"},
		{"/docs/", "docs"},
		{"/not-a-route", indexHTML},
		{"/../../etc/passwd", indexHTML},
		{"/_app/immutable/chunks/a1b2.js", chunkJS},
		{"/_app/immutable/chunks/gone.js", ""},
		{"/_app/somewhere", ""},
		{"/robots.txt", ""},
		{"/.hidden", ""},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			a := s.lookup(tt.path)
			if tt.want == "" {
				assert.Nil(t, a)
				return
			}
			require.NotNil(t, a)
			assert.Equal(t, tt.want, string(a.body))
		})
	}
}

func TestLoadSiteRequiresIndex(t *testing.T) {
	_, err := loadSite(fstest.MapFS{"gc.html": {Data: []byte("gc")}})
	assert.Error(t, err)
}
