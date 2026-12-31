// SPDX-License-Identifier: BSD-3-Clause

package commands_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/libhootl/redfish/redfishtest"
	"github.com/sineferro/roost/testing/fixtures"
	"github.com/sineferro/roost/testing/machines"
	"github.com/sineferro/roost/testing/testkit"
)

// taken are a raw capture and a trace of one BMC, built once and copied for each test.
func taken(t *testing.T) (capture, trace string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "taken")
	testkit.Must(t, machines.BuiltOnce("a capture and a trace", dir, func(out string) error {
		now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
		_, err := fixtures.Build(redfishtest.Path(redfishtest.Rackmount), out, fixtures.LocalTrace, 1, now, nil)
		return err
	}))
	return filepath.Join(dir, "capture"), filepath.Join(dir, "trace")
}

func TestSanitizerCommandsStop(t *testing.T) {
	out := t.TempDir()
	capture, trace := taken(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for name, args := range map[string][]string{
		"capture sanitize": {"--in", capture, "--out", filepath.Join(out, "capture")},
		"record sanitize":  {"--trace", trace, "--trace-out", filepath.Join(out, "trace")},
		"capture verify":   {"--in", capture},
		"record verify":    {trace},
	} {
		t.Run(name+" stops with the context it is run under, and leaves nothing", func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(ctx, append(strings.Fields(name), args...), nil, nil, &stdout, &stderr)
			if code != 2 || !strings.HasSuffix(stderr.String(), "the run was stopped: context canceled\n") {
				t.Errorf("exit %d, stderr %q; want 2 and the stop", code, stderr.String())
			}
			left, err := os.ReadDir(out)
			testkit.Must(t, err)
			if len(left) != 0 || stdout.Len() != 0 {
				t.Errorf("the stopped run left %v and said %q", left, stdout.String())
			}
		})
	}
}

// Zero is the default to the sanitizer, and no ceiling an operator may give.
func TestZeroCeilingsAreRefused(t *testing.T) {
	in := t.TempDir()
	for name, want := range map[string]string{
		"max-input": "--max-input is a count of bytes no lower than 4294967296\n",
		"max-body":  "--max-body is a count of bytes from 67108864 to 1073741824\n",
	} {
		conf := filepath.Join(t.TempDir(), "conf")
		testkit.Must(t, os.WriteFile(conf, []byte(name+": 0\n"), 0o600))
		for verb, args := range map[string][]string{
			"capture sanitize": {"--in", in, "--config", conf},
			"record sanitize":  {"--trace", in, "--config", conf},
			"capture verify":   {"--in", in, "--" + name, "0"},
		} {
			t.Run(verb+" refuses "+name+" 0", func(t *testing.T) {
				code, stderr := runWith(t, nil, append(strings.Fields(verb), args...)...)
				if code != 2 || stderr != "tyto "+verb+": "+want {
					t.Errorf("exit %d, stderr %q; want 2 and %q", code, stderr, want)
				}
			})
		}
	}
}
