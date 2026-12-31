// SPDX-License-Identifier: BSD-3-Clause

//go:build unix

package atrest

import "syscall"

// atOnce makes an open return at once, also that of a pipe that nobody reads.
const atOnce = syscall.O_NONBLOCK
