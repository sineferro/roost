// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/sanitize"
	"github.com/sineferro/roost/testing/authortest"
	"github.com/sineferro/roost/testing/machines"
)

// Which captures are read over a family does not hang on the capture named or the waivers the run was given: each is read
// as it verifies with its own, and one that cannot be is judged.
func TestFamilyVoters(t *testing.T) {
	t.Run("T-ROOST-130", func(t *testing.T) {
		dir := authortest.Empty(t)
		authortest.Probed(t, dir, "", "plain", "cap")
		authortest.Probed(t, dir, machines.Crafted(t, machines.Replace("machines/plain.yaml", "{code: Base.1.4.0.,",
			"{code: Base.1.5.0.,")), "plain", "two")
		given := filepath.Join(t.TempDir(), "given.jsonl")
		if err := os.WriteFile(given, []byte("\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		was := verifyReport
		t.Cleanup(func() { verifyReport = was })
		verifyReport = func(o sanitize.Output) (sanitize.Verdict, error) {
			if filepath.Base(o.In) == "two" && o.Waivers != given {
				return sanitize.Verdict{}, errors.New("a finding the roost's waivers do not waive")
			}
			return sanitize.Verdict{}, nil
		}
		code := func(t *testing.T, p Proposals) Fragment {
			t.Helper()
			i := slices.IndexFunc(p.Fragments, func(f Fragment) bool { return f.At == "/defaults/errors/code" })
			if i < 0 {
				t.Fatalf("%s: no code proposed in %+v", p.Capture, p.Fragments)
			}
			return p.Fragments[i]
		}
		run := func(t *testing.T, capture string) []Proposals {
			t.Helper()
			all, err := Propose(Request{Roost: dir, Capture: capture, Waivers: given})
			if err != nil {
				t.Fatalf("Propose of %q = %v", capture, err)
			}
			return all
		}
		want := code(t, run(t, "cap")[0])
		if want.Value == nil || !slices.ContainsFunc(want.Judgements, func(j string) bool {
			return strings.HasPrefix(j, "1 captures of the roost do not verify alone")
		}) {
			t.Fatalf("proposed %+v, want the code of the capture that verifies alone, the other judged", want)
		}
		got := code(t, run(t, "two")[0])
		if fmt.Sprint(got.Value) != fmt.Sprint(want.Value) || !slices.Equal(got.Judgements, want.Judgements) {
			t.Errorf("for two: %+v, want what is proposed for cap: %+v", got, want)
		}
		all := run(t, "")
		if got := code(t, all[0]); fmt.Sprint(got.Value) != fmt.Sprint(want.Value) {
			t.Errorf("over every capture, for cap: %+v, want %+v", got, want)
		}
		if got := code(t, all[1]); got.Value != nil || !slices.ContainsFunc(got.Judgements, func(j string) bool {
			return strings.HasPrefix(j, "another capture of the run proposes it:")
		}) {
			t.Errorf("over every capture, for two: %+v, want cap's value, proposed once", got)
		}
		t.Run("what is read over a family says which captures it is not read of, a relay's pattern too", func(t *testing.T) {
			verifyReport = func(sanitize.Output) (sanitize.Verdict, error) { return sanitize.Verdict{}, nil }
			dir := authortest.Empty(t)
			for name, level := range map[string]string{"cap": "SAT 1.12-rc1", "two": "SAT 1.13-rc1"} {
				authortest.Probed(t, dir, machines.Crafted(t, machines.Replace("machines/relay.yaml", "FirmwareVersion: SAT-L1",
					"FirmwareVersion: "+level)), "relay", name)
			}
			// judged says whether the unauthorised answer and the relay's pattern are each judged why.
			judged := func(t *testing.T, why string) (answer, relay bool) {
				t.Helper()
				all, err := Propose(Request{Roost: dir, Capture: "cap"})
				if err != nil {
					t.Fatalf("Propose = %v", err)
				}
				for _, f := range all[0].Fragments {
					if f.Class != AnswerForm && f.Class != Unkeyed {
						continue
					}
					if f.Value == nil {
						t.Errorf("%s at %s holds no value, so the test shows nothing", f.Class, f.At)
					}
					said := slices.ContainsFunc(f.Judgements, func(j string) bool { return strings.HasPrefix(j, why) })
					answer, relay = answer || said && f.Class == AnswerForm, relay || said && f.Class == Unkeyed
				}
				return answer, relay
			}
			const lost = "1 captures of the roost do not verify alone"
			for _, why := range []string{readAlone, lost} {
				if answer, relay := judged(t, why); answer || relay {
					t.Errorf("two captures that read are judged %q", why)
				}
			}
			if err := os.Remove(filepath.Join(dir, "captures/sanitized/two.sanitize-report.json")); err != nil {
				t.Fatal(err)
			}
			if answer, relay := judged(t, lost); !answer || !relay {
				t.Errorf("a capture does not read: the answer is judged so %v, the relay's pattern %v", answer, relay)
			}
			for i := range maxCaptures {
				if err := os.Mkdir(filepath.Join(dir, "captures/sanitized", fmt.Sprintf("more%d", i)), 0o750); err != nil {
					t.Fatal(err)
				}
			}
			if answer, relay := judged(t, readAlone); !answer || !relay {
				t.Errorf("past the bound, the answer is judged read alone: %v, the relay's pattern: %v", answer, relay)
			}
		})
	})
}
