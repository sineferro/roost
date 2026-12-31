// SPDX-License-Identifier: BSD-3-Clause

//go:build !testhooks

package strictjson

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sineferro/roost/testing/testkit"
)

// Nothing shows that a file is on the disk, but a closed one cannot be written there: a build that asks for it is refused.
func TestReleaseSyncs(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "file"))
	testkit.Must(t, err)
	testkit.Must(t, syncFile(f))
	testkit.Must(t, f.Close())
	if syncFile(f) == nil {
		t.Error("a closed file is said to be on the disk")
	}
}
