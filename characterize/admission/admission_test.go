// SPDX-License-Identifier: BSD-3-Clause

package admission_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sineferro/roost/characterize/admission"
	"github.com/sineferro/roost/program/exit"
)

const canary = "zq9canary"

// words and exits are each kind's fixed words and its exit.
var kinds = []struct {
	kind  admission.Kind
	words string
	exit  exit.Kind
}{
	{admission.KindFamily, "the capture's family is not among the profiles", exit.Policy},
	{admission.KindRelays, "the family's profile relays a controller the node does not serve, or none the capture relays",
		exit.Policy},
	{admission.KindLimits, "the family's profile has a negative limit, or a surface trigger or load step waits for more " +
		"connections or sessions than it allows", exit.Policy},
	{admission.NewKind("own", "a program's own words", exit.Usage), "a program's own words", exit.Usage},
	{admission.KindUsers, "the tree's bundles that serve IPMI differ in the ipmi.users of their family", exit.Policy},
	{admission.KindModel, "the platform cannot model the capture", exit.Policy},
}

func TestKinds(t *testing.T) {
	t.Parallel()
	t.Run("each kind has its words and its exit, and Error is the words whatever the cause", func(t *testing.T) {
		for _, c := range kinds {
			for _, cause := range []error{nil, errors.New(canary)} {
				r := admission.Refuse(c.kind, cause)
				if r.Error() != c.words || r.Kind != c.kind || c.kind.Exit() != c.exit {
					t.Errorf("%s: Error %q, exit %d; want %q and %d", c.kind, r.Error(), c.kind.Exit(), c.words, c.exit)
				}
			}
		}
	})
	t.Run("the words differ, and none is a format", func(t *testing.T) {
		seen := map[string]bool{}
		for _, c := range kinds {
			if c.words == "" || seen[c.words] || strings.Contains(c.words, "%") {
				t.Errorf("%s: words %q are empty, repeated or a format", c.kind, c.words)
			}
			seen[c.words] = true
		}
	})
	t.Run("no kind is refused, and exits internal", func(t *testing.T) {
		var k admission.Kind
		if r := admission.Refuse(k, errors.New(canary)); r.Error() != "refused" || k.Exit() != exit.Internal {
			t.Errorf("Error %q, exit %d; want refused and %d", r.Error(), k.Exit(), exit.Internal)
		}
	})
}

func TestKindOf(t *testing.T) {
	t.Parallel()
	cause := errors.New("cause")
	r := admission.Refuse(admission.KindLimits, cause)
	for name, err := range map[string]error{"the refusal itself": r, "wrapped": fmt.Errorf("context: %w", r),
		"joined": errors.Join(errors.New("other"), r), "wrapped twice": fmt.Errorf("a: %w", fmt.Errorf("b: %w", r))} {
		if k, ok := admission.KindOf(err); !ok || k != admission.KindLimits {
			t.Errorf("%s: KindOf = %q, %v; want %q", name, k, ok, admission.KindLimits)
		}
	}
	for name, err := range map[string]error{"nil": nil, "a plain error": cause, "a joined plain one": errors.Join(cause, cause)} {
		if k, ok := admission.KindOf(err); ok || k != (admission.Kind{}) {
			t.Errorf("%s: KindOf = %q, %v; want none", name, k, ok)
		}
	}
	t.Run("Unwrap reaches the cause", func(t *testing.T) {
		if !errors.Is(r, cause) || errors.Unwrap(r) != cause {
			t.Error("the refusal does not unwrap to its cause")
		}
		if errors.Unwrap(admission.Refuse(admission.KindModel, nil)) != nil {
			t.Error("a refusal of no cause unwraps to something")
		}
	})
}
