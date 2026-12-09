// Copyright (C) 2026 Tizian Bahr
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthcheck(t *testing.T) {
	srv := httptest.NewServer(newHandler(testSite(t), contentSecurityPolicy("*")))
	defer srv.Close()
	if err := healthcheck(srv.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}

	broken := httptest.NewServer(http.NotFoundHandler())
	defer broken.Close()
	if err := healthcheck(broken.Listener.Addr().String()); err == nil {
		t.Fatal("healthcheck passed against a server answering 404")
	}
}
