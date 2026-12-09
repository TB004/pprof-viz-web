// Copyright (C) 2026 Tizian Bahr
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHealthcheck(t *testing.T) {
	srv := httptest.NewServer(newHandler(testSite(t), contentSecurityPolicy("*")))
	defer srv.Close()
	assert.NoError(t, healthcheck(srv.Listener.Addr().String()))

	broken := httptest.NewServer(http.NotFoundHandler())
	defer broken.Close()
	assert.Error(t, healthcheck(broken.Listener.Addr().String()))
}
