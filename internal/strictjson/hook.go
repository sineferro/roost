// SPDX-License-Identifier: BSD-3-Clause

//go:build !testhooks

package strictjson

import "os"

func syncFile(f *os.File) error { return f.Sync() }
