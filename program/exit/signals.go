// SPDX-License-Identifier: BSD-3-Clause

package exit

import (
	"os"
	"os/signal"
	"syscall"
)

// Signals are those that end a run, for its clean-up: an interrupt, a termination and a terminal that closes. Under nohup a
// program ignores the last, which asking for it would undo.
func Signals() []os.Signal {
	all := []os.Signal{syscall.SIGINT, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		all = append(all, syscall.SIGHUP)
	}
	return all
}
