// SPDX-License-Identifier: BSD-3-Clause

package commands

import (
	"errors"
	"fmt"
	"testing"

	"github.com/sineferro/roost/characterize"
	"github.com/sineferro/roost/characterize/importer"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/program/exit"
)

func TestAuthorExit(t *testing.T) {
	t.Run("T-ROOST-026", func(t *testing.T) {
		for _, c := range []struct {
			err  error
			want exit.Kind
		}{
			{characterize.ErrCapture, exit.Usage}, {characterize.ErrTree, exit.Usage}, {characterize.ErrWrite, exit.Usage},
			{characterize.ErrLists, exit.Usage}, {roostdir.ErrNoDir, exit.Usage}, {importer.ErrAbsent, exit.Usage},
			{characterize.ErrReport, exit.Policy}, {characterize.ErrFamily, exit.Policy}, {characterize.ErrNoFamily, exit.Policy},
			{characterize.ErrKey, exit.Policy},
			{characterize.ErrRelays, exit.Policy},
			{characterize.ErrExists, exit.Policy}, {characterize.ErrBounds, exit.Policy}, {characterize.ErrSets, exit.Policy},
			{importer.ErrUnsanitized, exit.Policy}, {importer.ErrLimit, exit.Policy},
			{characterize.ErrVerify, exit.Internal},
		} {
			var got *exit.Error
			if !errors.As(aidExit(c.err), &got) || got.Kind != c.want {
				t.Errorf("%v exits as %v, want %v", c.err, got, c.want)
			}
		}
	})
}

func TestScaffoldExit(t *testing.T) {
	for _, c := range []struct {
		err   error
		kind  exit.Kind
		words string
	}{
		{characterize.ErrInterrupted, exitInterrupted, "a signal ended the run; nothing was written"},
		{fmt.Errorf("%w: %w", characterize.ErrLeft, characterize.ErrInterrupted), exitInterrupted,
			"a signal ended the run; what it wrote could not all be removed"},
		{fmt.Errorf("%w: %w", characterize.ErrLeft, characterize.ErrWrite), exit.Usage,
			"a file cannot be written, and what was written could not all be removed"},
		{characterize.ErrWrite, exit.Usage, "a file cannot be written"},
	} {
		var got *exit.Error
		if !errors.As(scaffoldExit(c.err), &got) || got.Kind != c.kind || got.Err.Error() != c.words {
			t.Errorf("scaffoldExit(%v) = %v, want kind %d saying %q", c.err, got, c.kind, c.words)
		}
	}
}
