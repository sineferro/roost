// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package e2e_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sineferro/roost/sanitize"
)

// A run of in-band output is marked from where it is made, and one stopped after that, or once it has reported, takes back its
// output and its report.
func TestInbandStopped(t *testing.T) {
	for _, at := range []string{"output", "reported"} {
		t.Run(at, func(t *testing.T) {
			base := outsideTrees(t)
			out := filepath.Join(base, "out")
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			marked := at == "output" // it is marked right after that step
			atPoint(t, at, func(string) {
				_, err := os.Lstat(filepath.Join(out, "UNSANITIZED"))
				marked = marked || err == nil
				stop()
			})
			err := sanitize.Run(ctx, inbandDir(t), sanitize.Settings{Key: keyFile(t, testKey), Out: out})
			if !errors.Is(err, context.Canceled) || !marked || !absent(t, out) || !absent(t, defaultReport(out)) {
				t.Errorf("Run = %v, marked %v; want it stopped and nothing left", err, marked)
			}
		})
	}
}
