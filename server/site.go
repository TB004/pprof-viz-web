// Copyright (C) 2026 Tizian Bahr
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// Files smaller than this are not worth a Content-Encoding.
const minGzipSize = 512

type asset struct {
	contentType  string
	cacheControl string
	body         []byte
	etag         string
	gzipped      []byte // nil when compression does not pay off
	gzipETag     string
}

// site is the whole build held in memory, keyed by URL path ("/gc.html").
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
		a, err := newAsset("/"+name, body)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		s["/"+name] = a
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

// lookup resolves a path as the file itself, `<route>.html` or
// `<route>/index.html`, falling back to the index page for extensionless paths.
// A missing `/_app/` asset is a 404: as HTML it would be cached immutable.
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
