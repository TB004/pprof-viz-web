// Copyright (C) 2026 Tizian Bahr
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func newHandler(s site, csp string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		for _, kv := range securityHeaders {
			h.Set(kv[0], kv[1])
		}
		h.Set("Content-Security-Policy", csp)

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		a := s.lookup(r.URL.Path)
		if a == nil {
			h.Set("Cache-Control", "no-cache")
			http.NotFound(w, r)
			return
		}

		h.Set("Content-Type", a.contentType)
		h.Set("Cache-Control", a.cacheControl)
		body, etag := a.body, a.etag
		if a.gzipped != nil {
			h.Add("Vary", "Accept-Encoding")
			if acceptsGzip(r.Header.Values("Accept-Encoding")) {
				body, etag = a.gzipped, a.gzipETag
				h.Set("Content-Encoding", "gzip")
				// ServeContent omits Content-Length once Content-Encoding is set;
				// it still replaces this for a range and drops it for a 304.
				h.Set("Content-Length", strconv.Itoa(len(body)))
			}
		}
		h.Set("ETag", etag)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	})
}

func acceptsGzip(headers []string) bool {
	for _, header := range headers {
		for entry := range strings.SplitSeq(header, ",") {
			coding, params, _ := strings.Cut(entry, ";")
			if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
				continue
			}
			key, value, _ := strings.Cut(params, "=")
			if strings.EqualFold(strings.TrimSpace(key), "q") {
				if q, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil && q <= 0 {
					return false
				}
			}
			return true
		}
	}
	return false
}
