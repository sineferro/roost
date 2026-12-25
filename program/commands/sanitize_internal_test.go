// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"context"
	"errors"
	"syscall"
	"testing"
)

func TestStoppable(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String()+" ends the run's context", func(t *testing.T) {
			err := stoppable(t.Context(), func(ctx context.Context) error {
				if err := syscall.Kill(syscall.Getpid(), sig); err != nil {
					t.Fatal(err)
				}
				<-ctx.Done()
				return ctx.Err()
			})
			if !errors.Is(err, context.Canceled) {
				t.Errorf("the run ended with %v, want its context cancelled", err)
			}
		})
	}
}
