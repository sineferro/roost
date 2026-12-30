// SPDX-License-Identifier: BSD-3-Clause

package exit

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"syscall"
	"testing"
)

func TestCode(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"nil is success", nil, 0},
		{"findings", &Error{Kind: Findings}, 1},
		{"usage", &Error{Kind: Usage}, 2},
		{"unreachable", &Error{Kind: Unreachable}, 3},
		{"policy", &Error{Kind: Policy}, 4},
		{"internal", &Error{Kind: Internal}, 5},
		{"wrapped typed error", fmt.Errorf("context: %w", &Error{Kind: Policy}), 4},
		{"untyped error is internal", errors.New("boom"), 5},
		{"outermost typed error wins", &Error{Kind: Policy, Err: fmt.Errorf("x: %w", &Error{Kind: Unreachable})}, 4},
		{"a typed error of kind OK is still a failure", &Error{Kind: OK}, 5},
		{"a typed nil pointer is internal", error((*Error)(nil)), 5},
		{"joined errors take the first typed one", errors.Join(errors.New("plain"), &Error{Kind: Unreachable}), 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Code(c.err); got != c.want {
				t.Fatalf("Code() = %d, want %d", got, c.want)
			}
		})
	}
}

func TestKinds(t *testing.T) {
	for _, k := range []Kind{10, 255} {
		if got := Code(&Error{Kind: k}); got != int(k) {
			t.Errorf("Code(Kind(%d)) = %d, want %d", k, got, k)
		}
	}
	// Codes 6 to 9 are a child program's, and 256 is not a process exit status.
	for _, k := range []Kind{6, 9, 256} {
		if got := Code(&Error{Kind: k}); got != int(Internal) {
			t.Errorf("Code(Kind(%d)) = %d, want %d", k, got, Internal)
		}
	}
}

func TestError(t *testing.T) {
	cause := errors.New("connection refused")
	e := &Error{Kind: Unreachable, Err: cause}
	if !errors.Is(e, cause) {
		t.Fatal("errors.Is(e, cause) = false")
	}
	for _, c := range []struct {
		e    *Error
		want string
	}{
		{e, "connection refused"},
		{&Error{Kind: Policy}, "exit kind 4"},
	} {
		if got := c.e.Error(); got != c.want {
			t.Errorf("Error() = %q, want %q", got, c.want)
		}
	}
}

func TestResolve(t *testing.T) {
	// Capture's precedence among its exit codes: 5, 4, 11, 3, 10, 12.
	capture := []Kind{Internal, Policy, 11, Unreachable, 10, 12}
	cases := []struct {
		name  string
		kinds []Kind
		want  Kind
	}{
		{"no kinds", nil, OK},
		{"only OK", []Kind{OK, OK}, OK},
		{"OK is skipped", []Kind{OK, 10}, 10},
		{"the tool's order, not numeric", []Kind{Unreachable, 11}, 11},
		{"most severe of three", []Kind{12, Unreachable, 10}, 3},
		{"a kind out of range is Internal", []Kind{Policy, Kind(300)}, Internal},
		{"an unlisted kind ranks below listed ones", []Kind{Usage, 12}, 12},
		{"unlisted kinds alone", []Kind{Usage}, 2},
		{"among unlisted kinds the higher code wins", []Kind{Findings, Usage}, 2},
	}
	t.Run("Internal ranks first, listed or not", func(t *testing.T) {
		for _, order := range [][]Kind{{Unreachable, Policy}, {11, Unreachable, Internal}} {
			if got := Resolve(order, 11, Unreachable, Internal); got != Internal {
				t.Errorf("Resolve(%v) = %d, want 5", order, got)
			}
		}
	})
	if got := Resolve([]Kind{11, Policy}, Policy, 11); got != 11 {
		t.Errorf("Resolve = %d, want 11, the first of the order", got)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Resolve(capture, c.kinds...); got != c.want {
				t.Fatalf("Resolve() = %d, want %d", got, c.want)
			}
		})
	}
}

func TestChild(t *testing.T) {
	t.Run("a child's code from 1 to 255 is passed on unchanged, wrapped or not", func(t *testing.T) {
		for _, code := range []int{1, 5, 255} {
			err := Child(code, errors.New("exited"))
			if got := Code(err); got != code {
				t.Errorf("Child(%d): code %d", code, got)
			}
			if got := Code(fmt.Errorf("ran: %w", err)); got != code {
				t.Errorf("Child(%d) wrapped: code %d", code, got)
			}
		}
	})
	t.Run("a code outside 1 to 255 is internal", func(t *testing.T) {
		for _, code := range []int{0, 256} {
			if got := Code(Child(code, nil)); got != int(Internal) {
				t.Errorf("Child(%d): code %d, want %d", code, got, Internal)
			}
		}
	})
}

func TestUsagef(t *testing.T) {
	err := Usagef("--%s is required", "target")
	if Code(err) != 2 || err.Error() != "--target is required" {
		t.Errorf("Usagef = %v, exit %d; want a usage error in those words", err, Code(err))
	}
	if Code(&Error{Kind: Policy}) == Code(err) {
		t.Error("a policy error exits as a usage error")
	}
}

func TestReport(t *testing.T) {
	for _, c := range []struct {
		name   string
		err    error
		code   int
		stderr string
	}{
		{"nil prints nothing", nil, 0, ""},
		{"a Child's code passes through, unprinted", Child(7, errors.New("HUNTER2")), 7, ""},
		{"an Internal error hides its text", &Error{Kind: Internal, Err: errors.New("HUNTER2")}, 5,
			"tyto x: internal error\n"},
		{"an untyped error is Internal, its text hidden", fmt.Errorf("wrapped: %w", errors.New("HUNTER2")), 5,
			"tyto x: internal error\n"},
		{"an Internalf prints its words", fmt.Errorf("HUNTER2: %w", Internalf("the listener failed")), 5,
			"tyto x: internal error: the listener failed\n"},
		{"a system's error prints its own words, and nothing of what it was given",
			fmt.Errorf("HUNTER2: %w", &fs.PathError{Op: "write", Path: "HUNTER2", Err: syscall.ENOSPC}), 5,
			"tyto x: internal error: no space left on device\n"},
		{"a usage error prints its words", Usagef("--max-body is a size"), 2, "tyto x: --max-body is a size\n"},
		{"a tool's own kind prints its words", &Error{Kind: 10, Err: errors.New("stopped: signal")}, 10,
			"tyto x: stopped: signal\n"},
		{"a wrapped typed error prints the outermost's words", fmt.Errorf("ctx: %w", Usagef("a fixed refusal")), 2,
			"tyto x: a fixed refusal\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var w bytes.Buffer
			if code := Report(&w, "tyto x", c.err); code != c.code || w.String() != c.stderr {
				t.Errorf("Report = %d, %q; want %d, %q", code, w.String(), c.code, c.stderr)
			}
			if strings.Contains(w.String(), "HUNTER2") {
				t.Errorf("Report printed a hidden text: %q", w.String())
			}
		})
	}
}

func TestBlock(t *testing.T) {
	rows := []Row{{OK, "done"}, {Usage, "a bad flag,\nor a bad file"}, {10, "partial"}, {-1, "the child's own"}}
	const want = "Exit codes:\n  0   done\n  2   a bad flag,\n      or a bad file\n  10  partial\n  else the child's own"
	if got := Block(rows); got != want {
		t.Errorf("Block =\n%s\nwant\n%s", got, want)
	}
	if got := Block(rows[:3]); got == want {
		t.Error("Block of fewer rows is the same block: it draws nothing from them")
	}
}
