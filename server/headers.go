// Copyright (C) 2026 Tizian Bahr
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"mime"
	"net/http"
	"path"
	"strings"
)

// contentTypes takes precedence over the mime package, whose table comes from
// the host and is nearly empty on scratch. Responses are sent with nosniff.
var contentTypes = map[string]string{
	".css":         "text/css; charset=utf-8",
	".html":        "text/html; charset=utf-8",
	".ico":         "image/x-icon",
	".js":          "text/javascript; charset=utf-8",
	".json":        "application/json",
	".png":         "image/png",
	".svg":         "image/svg+xml",
	".txt":         "text/plain; charset=utf-8",
	".wasm":        "application/wasm",
	".webmanifest": "application/manifest+json",
	".webp":        "image/webp",
	".woff2":       "font/woff2",
	".xml":         "text/xml; charset=utf-8",
}

func contentType(urlPath string, body []byte) string {
	ext := strings.ToLower(path.Ext(urlPath))
	if t, ok := contentTypes[ext]; ok {
		return t
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return http.DetectContentType(body)
}

func compressible(contentType string) bool {
	mediaType, _, _ := strings.Cut(contentType, ";")
	switch mediaType {
	case "application/json", "application/manifest+json", "application/wasm", "image/svg+xml", "image/x-icon":
		return true
	}
	return strings.HasPrefix(mediaType, "text/")
}

func cacheControl(urlPath string) string {
	switch {
	case strings.HasPrefix(urlPath, "/_app/immutable/"):
		return "public, max-age=31536000, immutable"
	case strings.HasPrefix(urlPath, "/icons/"), urlPath == "/favicon.ico":
		return "public, max-age=86400"
	default:
		return "no-cache"
	}
}

// securityHeaders go on every response. HSTS only takes effect once the TLS
// proxy in front passes it on.
var securityHeaders = [][2]string{
	{"X-Content-Type-Options", "nosniff"},
	{"X-Frame-Options", "DENY"},
	{"Referrer-Policy", "no-referrer"},
	{"Cross-Origin-Opener-Policy", "same-origin"},
	{"Strict-Transport-Security", "max-age=31536000; includeSubDomains"},
	{"Permissions-Policy", "geolocation=(), camera=(), microphone=(), payment=()"},
}

// contentSecurityPolicy needs 'unsafe-inline' for the pre-paint theme script in
// app.html and 'wasm-unsafe-eval' for the zstd codec behind `.ppvz` archives.
func contentSecurityPolicy(collectorOrigins string) string {
	return strings.Join([]string{
		"default-src 'self'",
		"script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'",
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' data:",
		"font-src 'self'",
		"worker-src 'self' blob:",
		"manifest-src 'self'",
		"connect-src 'self' " + collectorOrigins,
		"base-uri 'none'",
		"frame-ancestors 'none'",
		"form-action 'none'",
	}, "; ")
}
