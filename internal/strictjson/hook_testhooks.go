// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package strictjson

import (
	"os"
	"sync/atomic"
)

// OnSync calls f in place of writing a file to the disk, which Replace does before its rename. nil undoes it.
func OnSync(f func(*os.File) error) { syncing.Store(&f) }

var syncing atomic.Pointer[func(*os.File) error]

func syncFile(f *os.File) error {
	if s := syncing.Load(); s != nil && *s != nil {
		return (*s)(f)
	}
	return f.Sync()
}
