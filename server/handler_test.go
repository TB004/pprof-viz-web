// Copyright (C) 2026 Tizian Bahr
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
		if err != nil {
			t.Fatal(err)
		}
		r = zr
	}
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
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
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status %d", resp.StatusCode)
			}
			if got := resp.Header.Get("Content-Type"); got != tt.contentType {
				t.Errorf("Content-Type %q, want %q", got, tt.contentType)
			}
			if got := resp.Header.Get("Cache-Control"); got != tt.cacheControl {
				t.Errorf("Cache-Control %q, want %q", got, tt.cacheControl)
			}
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
			if got := resp.Header.Get(kv[0]); got != kv[1] {
				t.Errorf("status %d: %s = %q, want %q", resp.StatusCode, kv[0], got, kv[1])
			}
		}
		csp := resp.Header.Get("Content-Security-Policy")
		if !strings.Contains(csp, "connect-src 'self' https://agent.internal:9090;") ||
			!strings.Contains(csp, "'wasm-unsafe-eval'") {
			t.Errorf("status %d: Content-Security-Policy %q", resp.StatusCode, csp)
		}
	}
}

func TestStatusCodes(t *testing.T) {
	s := testSite(t)
	if resp := serve(t, s, http.MethodGet, "/_app/immutable/chunks/gone.js", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("missing chunk: status %d", resp.StatusCode)
	}
	resp := serve(t, s, http.MethodPost, "/", nil)
	if resp.StatusCode != http.StatusMethodNotAllowed || resp.Header.Get("Allow") != "GET, HEAD" {
		t.Errorf("POST: status %d, Allow %q", resp.StatusCode, resp.Header.Get("Allow"))
	}
	resp = serve(t, s, http.MethodHead, "/", nil)
	if resp.StatusCode != http.StatusOK || readBody(t, resp) != "" || resp.Header.Get("Content-Length") == "" {
		t.Errorf("HEAD: status %d, Content-Length %q", resp.StatusCode, resp.Header.Get("Content-Length"))
	}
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
			if got := resp.Header.Get("Content-Encoding") == "gzip"; got != tt.gzip {
				t.Fatalf("gzip %v, want %v", got, tt.gzip)
			}
			if resp.Header.Get("Vary") != "Accept-Encoding" {
				t.Errorf("Vary %q", resp.Header.Get("Vary"))
			}
			if resp.Header.Get("Content-Length") == "" {
				t.Error("no Content-Length")
			}
			if got := readBody(t, resp); got != indexHTML {
				t.Errorf("body %q", got)
			}
		})
	}

	// Too small to be worth compressing, and not a compressible type.
	for _, p := range []string{"/manifest.webmanifest", "/icons/icon-32.png"} {
		resp := serve(t, s, http.MethodGet, p, http.Header{"Accept-Encoding": {"gzip"}})
		if resp.Header.Get("Content-Encoding") != "" || resp.Header.Get("Vary") != "" {
			t.Errorf("%s: Content-Encoding %q, Vary %q", p, resp.Header.Get("Content-Encoding"), resp.Header.Get("Vary"))
		}
	}
}

func TestConditionalRequests(t *testing.T) {
	s := testSite(t)
	for _, enc := range []string{"", "gzip"} {
		first := serve(t, s, http.MethodGet, "/gc", http.Header{"Accept-Encoding": {enc}})
		etag := first.Header.Get("ETag")
		if etag == "" {
			t.Fatalf("%q: no ETag", enc)
		}
		again := serve(t, s, http.MethodGet, "/gc", http.Header{"Accept-Encoding": {enc}, "If-None-Match": {etag}})
		if again.StatusCode != http.StatusNotModified {
			t.Errorf("%q: revalidation status %d", enc, again.StatusCode)
		}
	}
	plain := serve(t, s, http.MethodGet, "/gc", nil).Header.Get("ETag")
	gzipped := serve(t, s, http.MethodGet, "/gc", http.Header{"Accept-Encoding": {"gzip"}}).Header.Get("ETag")
	if plain == gzipped {
		t.Errorf("plain and gzip representations share the ETag %s", plain)
	}
}
