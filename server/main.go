// Copyright (C) 2026 Tizian Bahr
// SPDX-License-Identifier: GPL-3.0-or-later

// Command pprof-viz-web serves the static SvelteKit build of pprof-viz-web.
//
// It speaks plain HTTP/1.1 only. TLS, HTTP/2 and HTTP/3 are the job of the
// reverse proxy in front of it, which is also what makes the origin a secure
// context: service workers, the Origin Private File System and persistent
// storage all require HTTPS or localhost.
//
// The whole site is read into memory at startup, together with a gzip copy of
// every file that compresses well, so a request never touches the disk and
// only paths that exist in the build can ever be served.
//
// Configuration comes from the environment:
//
//	LISTEN_ADDRESS     address to listen on (default ":8080")
//	SITE_ROOT          directory holding the build (default "/srv")
//	COLLECTOR_ORIGINS  origins the CSP lets the app connect to (default "*")
//
// "pprof-viz-web healthcheck" requests the index page from a running server on
// LISTEN_ADDRESS and exits non-zero unless it answers 200; the scratch image
// has no shell or wget to do that for its HEALTHCHECK.
package main

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

const (
	defaultListenAddress    = ":8080"
	defaultSiteRoot         = "/srv"
	defaultCollectorOrigins = "*"

	// Files smaller than this are not worth a Content-Encoding.
	minGzipSize = 512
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

type config struct {
	listenAddress    string
	siteRoot         string
	collectorOrigins string
}

func loadConfig(getenv func(string) string) (config, error) {
	cfg := config{
		listenAddress:    cmp.Or(getenv("LISTEN_ADDRESS"), defaultListenAddress),
		siteRoot:         cmp.Or(getenv("SITE_ROOT"), defaultSiteRoot),
		collectorOrigins: cmp.Or(strings.Join(strings.Fields(getenv("COLLECTOR_ORIGINS")), " "), defaultCollectorOrigins),
	}
	// The origins are spliced into the CSP as one directive's source list; a
	// separator would let the value end that directive and start another.
	if strings.ContainsAny(cfg.collectorOrigins, ";,") || strings.ContainsFunc(cfg.collectorOrigins, unicode.IsControl) {
		return config{}, fmt.Errorf("COLLECTOR_ORIGINS must be a space-separated list of origins, got %q", cfg.collectorOrigins)
	}
	return cfg, nil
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

// asset is one file of the build, ready to be written out.
type asset struct {
	contentType  string
	cacheControl string
	body         []byte
	etag         string
	// gzipped is nil when compressing the file does not pay off.
	gzipped  []byte
	gzipETag string
}

// site maps a URL path ("/gc.html") to its file.
type site map[string]*asset

func loadSite(fsys fs.FS) (site, error) {
	s := site{}
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		urlPath := "/" + name
		a, err := newAsset(urlPath, body)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		s[urlPath] = a
		return nil
	})
	if err != nil {
		return nil, err
	}
	if s["/index.html"] == nil {
		return nil, errors.New("no index.html")
	}
	return s, nil
}

func newAsset(urlPath string, body []byte) (*asset, error) {
	sum := sha256.Sum256(body)
	tag := hex.EncodeToString(sum[:12])
	a := &asset{
		contentType:  contentType(urlPath, body),
		cacheControl: cacheControl(urlPath),
		body:         body,
		etag:         `"` + tag + `"`,
	}
	if len(body) < minGzipSize || !compressible(a.contentType) {
		return a, nil
	}
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(body); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if buf.Len() < len(body)*9/10 {
		a.gzipped = buf.Bytes()
		a.gzipETag = `"` + tag + `-gzip"`
	}
	return a, nil
}

// contentTypes is consulted before the mime package, whose table depends on
// the host's /etc/mime.types — and the scratch image has none, so it would not
// know a web manifest or a font. Wrong types matter here: every response is
// sent with nosniff, and WebAssembly only streams as application/wasm.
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
		// Content-hashed filenames: the URL changes whenever the bytes do.
		return "public, max-age=31536000, immutable"
	case strings.HasPrefix(urlPath, "/icons/"), urlPath == "/favicon.ico":
		// Referenced by stable names, so cached for a day only.
		return "public, max-age=86400"
	default:
		// HTML, the service worker and the version manifest: always revalidate,
		// so a deploy is picked up on the next visit.
		return "no-cache"
	}
}

// lookup resolves a request path the way SvelteKit's static adapter lays out
// prerendered routes: as the file itself, as `<route>.html`, or as
// `<route>/index.html`. Any other extensionless path outside `/_app/` falls
// back to the index page, so a deep link keeps working if a route is ever added
// without a rebuild here. A missing asset is a 404 rather than that HTML: under
// `/_app/immutable/` it would be cached for a year.
func (s site) lookup(urlPath string) *asset {
	p := path.Clean("/" + urlPath)
	for _, candidate := range []string{p, p + ".html", path.Join(p, "index.html")} {
		if a := s[candidate]; a != nil {
			return a
		}
	}
	if strings.HasPrefix(p, "/_app/") || path.Ext(p) != "" {
		return nil
	}
	return s["/index.html"]
}

func contentSecurityPolicy(collectorOrigins string) string {
	// `connect-src` has to reach whatever collector the user configures, so it
	// is wide by default; COLLECTOR_ORIGINS narrows it.
	// `unsafe-inline` covers the pre-paint theme script in app.html.
	// `wasm-unsafe-eval` is required to instantiate the zstd codec that reads
	// and writes `.ppvz` archives; it permits WebAssembly only, not `eval`.
	// Without it, saving and loading collections fails.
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

// securityHeaders go on every response, errors included. HSTS is meaningless
// over the plain HTTP this server speaks, but it is passed on by the TLS proxy
// in front of it.
var securityHeaders = [][2]string{
	{"X-Content-Type-Options", "nosniff"},
	{"X-Frame-Options", "DENY"},
	{"Referrer-Policy", "no-referrer"},
	{"Cross-Origin-Opener-Policy", "same-origin"},
	{"Strict-Transport-Security", "max-age=31536000; includeSubDomains"},
	{"Permissions-Policy", "geolocation=(), camera=(), microphone=(), payment=()"},
}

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
				// ServeContent leaves Content-Length out once Content-Encoding is
				// set, assuming the bytes are compressed on the fly. They are not;
				// it still overwrites this for a range and drops it for a 304.
				h.Set("Content-Length", strconv.Itoa(len(body)))
			}
		}
		// ServeContent answers conditional and range requests from the ETag.
		h.Set("ETag", etag)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	})
}

// acceptsGzip reports whether an Accept-Encoding header lists gzip with a
// non-zero quality.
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

func healthcheck(listenAddress string) error {
	host, port, err := net.SplitHostPort(listenAddress)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	client := &http.Client{
		Timeout:   3 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %s", resp.Status)
	}
	return nil
}
