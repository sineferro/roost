// SPDX-License-Identifier: BSD-3-Clause

package testkit

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sineferro/libhootl/testing/isolate"
)

// Loopback is a listen address, port 0, on a loopback address of its own where the system has more than one.
func Loopback() string { return isolate.Loopback() }

// Unstarted is a server of h at a Loopback address, which its caller edits and starts.
func Unstarted(t testing.TB, h http.Handler) *httptest.Server {
	t.Helper()
	return isolate.Server(t, h)
}
