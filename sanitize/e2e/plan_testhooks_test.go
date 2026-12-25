// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package e2e_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/sanitize"
)

func TestPlanStoppedMidRun(t *testing.T) {
	t.Run("a run stopped while it writes takes away its output and report and nothing it found there", func(t *testing.T) {
		r := aRoost(t)
		in, _ := rawIn(t, r, "unit-1")
		before := snapshot(t, r)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var staged string
		writes := 0
		sanitize.OnStep(func(step, path string) {
			switch step {
			case "output":
				staged = path
			case "write":
				writes++
				cancel()
			}
		})
		t.Cleanup(func() { sanitize.OnStep(nil) })
		p := prepared(t, settingsIn(t, r))
		err := p.Run(ctx, in, false)
		if staged == "" {
			t.Fatal("the run never made its output")
		}
		if exit.Code(err) != 2 || !errors.Is(err, context.Canceled) {
			t.Errorf("Run = %v (exit %d), want a usage error that wraps the cancellation", err, exit.Code(err))
		}
		if writes != 1 {
			t.Errorf("%d bodies were written, want the run to stop at the next one after the cancellation", writes)
		}
		sameSnapshot(t, "the roost", before, snapshot(t, r))
	})
	t.Run("a run stopped while it reads stops at the next body, with nothing made", func(t *testing.T) {
		r := aRoost(t)
		in, _ := rawIn(t, r, "unit-1")
		before := snapshot(t, r)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		reads := 0
		atPoint(t, "read", func(string) {
			reads++
			cancel()
		})
		p := prepared(t, settingsIn(t, r))
		if err := p.Run(ctx, in, false); exit.Code(err) != 2 || !errors.Is(err, context.Canceled) {
			t.Errorf("Run = %v, want a usage error that wraps the cancellation", err)
		}
		if reads != 1 {
			t.Errorf("%d bodies were read, want the run to stop at the next one after the cancellation", reads)
		}
		sameSnapshot(t, "the roost", before, snapshot(t, r))
	})
	t.Run("a run stopped once it has reported takes away its output and report and promotes nothing", func(t *testing.T) {
		r := aRoost(t)
		in, _ := rawIn(t, r, "unit-1")
		before := snapshot(t, r)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		reached := false
		atPoint(t, "reported", func(string) {
			reached = true
			cancel()
		})
		p := prepared(t, settingsIn(t, r))
		err := p.Run(ctx, in, false)
		if !reached || exit.Code(err) != 2 || !errors.Is(err, context.Canceled) {
			t.Errorf("reported %v, Run = %v; want a usage error that wraps the cancellation", reached, err)
		}
		sameSnapshot(t, "the roost", before, snapshot(t, r))
	})
	t.Run("the staging root a stopped run made stays, empty, and the raw output is not touched", func(t *testing.T) {
		r := aRoost(t)
		in, _ := slimBuild(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		atPoint(t, "write", func(string) { cancel() })
		p := prepared(t, settingsIn(t, r))
		if err := p.Run(ctx, in, false); exit.Code(err) != 2 {
			t.Fatalf("Run = %v, want a usage error", err)
		}
		if got := entries(t, filepath.Join(r, "captures", "raw")); len(got) != 0 {
			t.Errorf("captures/raw holds %v, want nothing", got)
		}
		if !absent(t, filepath.Join(r, "captures", "sanitized")) {
			t.Error("a stopped run made captures/sanitized")
		}
	})
	t.Run("a run stopped at its last write stops in the scan and takes away what it made", func(t *testing.T) {
		r := aRoost(t)
		in, _ := rawIn(t, r, "unit-1")
		before := snapshot(t, r)
		st := settingsIn(t, r)
		total := 0
		atPoint(t, "write", func(string) { total++ })
		whole := st
		whole.Out = filepath.Join(t.TempDir(), "whole")
		if err := prepared(t, whole).Run(t.Context(), in, false); err != nil || total == 0 {
			t.Fatalf("the whole run = %v after %d writes, want a clean run", err, total)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		writes, reported := 0, false
		sanitize.OnStep(func(step, _ string) {
			switch step {
			case "write":
				if writes++; writes == total {
					cancel()
				}
			case "reported":
				reported = true
			}
		})
		err := prepared(t, st).Run(ctx, in, false)
		if reported || writes != total || !errors.Is(err, context.Canceled) {
			t.Errorf("reported %v after %d of %d writes, Run = %v; want the scan stopped", reported, writes, total, err)
		}
		sameSnapshot(t, "the roost", before, snapshot(t, r))
	})
}

func TestPairedStopped(t *testing.T) {
	recorded, _ := tracePlanted(t, hostAuthority)
	for _, point := range []string{"trace sidecar", "reported"} {
		t.Run("a run on a trace and a metrics file alone, stopped at "+point+", leaves nothing", func(t *testing.T) {
			dir := t.TempDir()
			st := sanitize.Settings{Key: keyFile(t, testKey), Trace: filepath.Join(recorded, partTrace),
				TraceOut: filepath.Join(dir, "trace"), Metrics: writeTemp(t, "metrics.prom", "up 1\n"),
				MetricsOut: filepath.Join(dir, "metrics.prom"), EmitMap: filepath.Join(dir, "map")}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			reached := 0
			atPoint(t, point, func(string) {
				reached++
				cancel()
			})
			err := sanitize.RunPaired(ctx, st)
			if reached != 1 || exit.Code(err) != 2 || !errors.Is(err, context.Canceled) {
				t.Errorf("RunPaired = %v after %d steps, want a usage error that wraps the cancellation at the first",
					err, reached)
			}
			if got := entries(t, dir); len(got) != 0 {
				t.Errorf("the outputs' directory holds %v, want nothing", got)
			}
		})
	}
}
