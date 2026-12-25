// SPDX-License-Identifier: BSD-3-Clause

//go:build !testhooks

package capture

import (
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/wire"
)

func hook(method, target string) (string, string) { return method, target }

func headerHook(_, _ string, headers []wire.Header) []wire.Header { return headers }

func linkHook(capdir.Link) error { return nil }

func volatileHook(capdir.Volatile) error { return nil }

func firstHook(string, answer) {}

func killHook(string, int) {}
