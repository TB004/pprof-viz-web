// Copyright (C) 2026 Tizian Bahr
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func serve(t *testing.T, s site, method, target string, header http.Header) *http.Response {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range header {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	newHandler(s, contentSecurityPolicy("https://agent.internal:9090")).ServeHTTP(rec, req)
	return rec.Result()
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	var r io.Reader = resp.Body
	if resp.Header.Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(resp.Body)
		require.NoError(t, err)
		r = zr
	}
	b, err := io.ReadAll(r)
	require.NoError(t, err)
	return string(b)
}

func TestHeaders(t *testing.T) {
	s := testSite(t)
	tests := []struct {
		path         string
		contentType  string
		cacheControl string
	}{
		{"/", "text/html; charset=utf-8", "no-cache"},
		{"/_app/immutable/chunks/a1b2.js", "text/javascript; charset=utf-8", "public, max-age=31536000, immutable"},
		{"/_app/immutable/assets/zstd.wasm", "application/wasm", "public, max-age=31536000, immutable"},
		{"/_app/immutable/assets/geist.woff2", "font/woff2", "public, max-age=31536000, immutable"},
		{"/_app/version.json", "application/json", "no-cache"},
		{"/icons/icon-32.png", "image/png", "public, max-age=86400"},
		{"/manifest.webmanifest", "application/manifest+json", "no-cache"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			resp := serve(t, s, http.MethodGet, tt.path, nil)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			assert.Equal(t, tt.contentType, resp.Header.Get("Content-Type"))
			assert.Equal(t, tt.cacheControl, resp.Header.Get("Cache-Control"))
		})
	}
}

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	s := testSite(t)
	for _, resp := range []*http.Response{
		serve(t, s, http.MethodGet, "/", nil),
		serve(t, s, http.MethodGet, "/_app/immutable/chunks/gone.js", nil),
		serve(t, s, http.MethodPost, "/", nil),
	} {
		for _, kv := range securityHeaders {
			assert.Equal(t, kv[1], resp.Header.Get(kv[0]), "status %d", resp.StatusCode)
		}
		csp := resp.Header.Get("Content-Security-Policy")
		assert.Contains(t, csp, "connect-src 'self' https://agent.internal:9090;")
		assert.Contains(t, csp, "'wasm-unsafe-eval'")
	}
}

func TestStatusCodes(t *testing.T) {
	s := testSite(t)

	resp := serve(t, s, http.MethodGet, "/_app/immutable/chunks/gone.js", nil)
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)

	resp = serve(t, s, http.MethodPost, "/", nil)
	assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
	assert.Equal(t, "GET, HEAD", resp.Header.Get("Allow"))

	resp = serve(t, s, http.MethodHead, "/", nil)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.NotEmpty(t, resp.Header.Get("Content-Length"))
	assert.Empty(t, readBody(t, resp))
}

func TestGzip(t *testing.T) {
	s := testSite(t)
	tests := []struct {
		acceptEncoding string
		gzip           bool
	}{
		{"", false},
		{"gzip", true},
		{"br, GZIP;q=0.5, zstd", true},
		{"gzip;q=0", false},
		{"gzip; q=0.0, br", false},
		{"deflate, br", false},
	}
	for _, tt := range tests {
		t.Run(tt.acceptEncoding, func(t *testing.T) {
			resp := serve(t, s, http.MethodGet, "/", http.Header{"Accept-Encoding": {tt.acceptEncoding}})
			assert.Equal(t, tt.gzip, resp.Header.Get("Content-Encoding") == "gzip")
			assert.Equal(t, "Accept-Encoding", resp.Header.Get("Vary"))
			assert.NotEmpty(t, resp.Header.Get("Content-Length"))
			assert.Equal(t, indexHTML, readBody(t, resp))
		})
	}

	// Too small to be worth compressing, and not a compressible type.
	for _, p := range []string{"/manifest.webmanifest", "/icons/icon-32.png"} {
		resp := serve(t, s, http.MethodGet, p, http.Header{"Accept-Encoding": {"gzip"}})
		assert.Empty(t, resp.Header.Get("Content-Encoding"), p)
		assert.Empty(t, resp.Header.Get("Vary"), p)
	}
}

func TestConditionalRequests(t *testing.T) {
	s := testSite(t)
	etags := map[string]string{}
	for _, enc := range []string{"", "gzip"} {
		etag := serve(t, s, http.MethodGet, "/gc", http.Header{"Accept-Encoding": {enc}}).Header.Get("ETag")
		require.NotEmpty(t, etag, enc)
		etags[enc] = etag

		again := serve(t, s, http.MethodGet, "/gc", http.Header{"Accept-Encoding": {enc}, "If-None-Match": {etag}})
		assert.Equal(t, http.StatusNotModified, again.StatusCode, enc)
	}
	assert.NotEqual(t, etags[""], etags["gzip"], "plain and gzip representations share an ETag")
}
