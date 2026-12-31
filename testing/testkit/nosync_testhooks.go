// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package testkit

import (
	"os"

	"github.com/sineferro/roost/internal/strictjson"
)

// A capture's journal is synced after each request, tens of thousands of times over the tests, and on a disk they would
// wait longer for that than for all else. No test can see a loss of power. A child process of a test binary does the same.
func init() { strictjson.OnSync(func(*os.File) error { return nil }) }
