// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/testing/fixtures"
)

const plantedSecret = "Planted-Secret-77"

// drawnFor is what a run drew for one original: its pseudonym, whether that is in the original's own shape, and whether the
// original is a word, swept only at its classed places.
type drawnFor struct {
	class, original, pseudonym string
	shaped, word, image        bool
}

// draws is what a run drew, in the order it collected the originals.
type draws struct {
	drew bool
	all  []drawnFor
}

// drawnIn is what the run r drew. It skips a test of the build without the test hooks, which alone show it.
func drawnIn(t *testing.T, r ran) []drawnFor {
	t.Helper()
	if r.draws == nil {
		t.Skip("what a run draws is seen by the test hooks alone")
	}
	if !r.draws.drew {
		t.Fatalf("the run drew nothing: exit %d (%q)", r.code, r.stderr)
	}
	return r.draws.all
}

// lineFor is the one drawn for the original of class; it fails unless there is exactly one.
func lineFor(t *testing.T, lines []drawnFor, class, original string) drawnFor {
	t.Helper()
	var got []drawnFor
	for _, l := range lines {
		// A MAC is one original in every case, in the notation the run met first; its pseudonym takes the case asked
		// for, as the sweep writes it in each place.
		if l.class == class && (l.original == original || class == "mac" && strings.EqualFold(l.original, original)) {
			if l.original != original && original == strings.ToUpper(original) {
				l.original, l.pseudonym = original, strings.ToUpper(l.pseudonym)
			}
			got = append(got, l)
		}
	}
	if len(got) != 1 {
		t.Fatalf("%d originals %s %q, want one", len(got), class, original)
	}
	return got[0]
}

// pseudonymOf is what the run r drew for value of class.
func pseudonymOf(t *testing.T, r ran, class, value string) string {
	t.Helper()
	return lineFor(t, drawnIn(t, r), class, value).pseudonym
}

func TestDrawn(t *testing.T) {
	t.Run("T-SAN-023", func(t *testing.T) {
		p := planted()
		p.Edits = append(p.Edits, fixtures.Set{Path: "/redfish/v1/AccountService/Accounts/1", Pointer: "/Password",
			JSON: `"` + plantedSecret + `"`})
		in, inM := buildSlim(t, p)
		t.Run("each original has one pseudonym, which the output holds in its place, and a secret has none", func(t *testing.T) {
			out, r := sanitized(t, in, testKey, "--keep-logs")
			all := drawnIn(t, r)
			for _, l := range all {
				if l.original == "" || l.pseudonym == "" || l.original == l.pseudonym {
					t.Errorf("for %q was drawn %q", l.original, l.pseudonym)
				}
			}
			din, dout := openCapture(t, in), openCapture(t, out)
			if got, want := pseudonymOf(t, r, "serial", plantedSerial), serialOf(t, din, dout); got != want {
				t.Errorf("for the serial was drawn %q, and the output has %q", got, want)
			}
			target := strings.TrimPrefix(dout.Capture.Target, "https://")
			if got := pseudonymOf(t, r, "name", "bmc-planted.example"); got != target {
				t.Errorf("for the target's name was drawn %q, and the output has %q", got, target)
			}
			pseudonymOf(t, r, "account", "planted-operator")
			pseudonymOf(t, r, "ip", "203.0.113.17")
			drawnAtEveryPosition(t, inM, din, dout, all)
			if holdsOriginal(all, plantedSecret) {
				t.Error("a pseudonym was drawn for the secret")
			}
		})
		t.Run("a number and a string of the same digits have one pseudonym", func(t *testing.T) {
			const chassis = "/redfish/v1/Chassis/x"
			out, _ := sanitized(t, small(t, nil, jsonAt(sys, `{"SerialNumber": 98765432}`),
				jsonAt(chassis, `{"SerialNumber": "98765432"}`)), testKey)
			text := stringAt(t, decoded(t, bodyFor(t, out, chassis)), "/SerialNumber")
			if body := bodyText(t, out, sys); text == "98765432" || !strings.Contains(body, text) {
				t.Errorf("the string became %q, and the number %s", text, body)
			}
		})
		drawnForms(t)
	})
}

// drawnForms holds that a suffix of a model is drawn for in its own shape, and that an original that is a word goes only where
// it is classed.
func drawnForms(t *testing.T) {
	const model, word = "RVS-A99GE-QX124", "Thermal"
	in := small(t, nil,
		jsonAt(sys, `{"@odata.type": "#ComputerSystem.v1_29_0.ComputerSystem", "Model": "`+model+`"}`),
		jsonAt("/redfish/v1/AccountService/Accounts/1", classify("UserName", word)),
		jsonAt("/redfish/v1/AccountService/Accounts/2", classify("UserName", "planted-operator")),
		jsonAt("/redfish/v1/Chassis/x", `{"Description": "built as QX124, cooled by `+word+` rules"}`))
	out, r := sanitized(t, in, testKey)
	all := drawnIn(t, r)
	description := stringAt(t, decoded(t, bodyFor(t, out, "/redfish/v1/Chassis/x")), "/Description")

	t.Run("a shaped name is drawn for in its shape, and goes from another resource too", func(t *testing.T) {
		suffix := strings.TrimPrefix(stringAt(t, decoded(t, bodyFor(t, out, sys)), "/Model"), "RVS-A99GE-")
		shaped := lineFor(t, all, "name", "QX124")
		if !shaped.shaped || shaped.pseudonym != suffix || !sameShape("QX124", suffix) || suffix == "QX124" {
			t.Errorf("for the suffix was drawn %+v; want it shaped, and the output's %q", shaped, suffix)
		}
		if plain := lineFor(t, all, "name", "bmc.small.example"); plain.shaped {
			t.Errorf("a host name's %+v says it was drawn in its shape", plain)
		}
		if !strings.Contains(description, "built as "+suffix+",") {
			t.Errorf("the description became %q; want %q in it", description, suffix)
		}
	})

	t.Run("a word-like original goes only at its classed places", func(t *testing.T) {
		flagged := lineFor(t, all, "account", word)
		if !flagged.word || lineFor(t, all, "account", "planted-operator").word {
			t.Errorf("the word-like account %+v is no word, or the plain one is", flagged)
		}
		if !strings.Contains(description, "cooled by "+word+" rules") {
			t.Errorf("the description became %q; want the word kept where it is not classed", description)
		}
		user := stringAt(t, decoded(t, bodyFor(t, out, "/redfish/v1/AccountService/Accounts/1")), "/UserName")
		if user != flagged.pseudonym {
			t.Errorf("the word at a classed place became %q, want %q", user, flagged.pseudonym)
		}
	})
}

// drawnAtEveryPosition holds that for each planted value of a mapped class, wherever a body string is that value whole,
// the run drew, for an original of the value's class, the string the output holds there, in any notation of it.
func drawnAtEveryPosition(t *testing.T, m fixtures.Manifest, din, dout *capdir.Dir, lines []drawnFor) {
	t.Helper()
	checked := map[identity.Class]int{}
	for _, e := range m {
		switch e.Class {
		case identity.Serial, identity.UUID, identity.MAC, identity.IP, identity.Name, identity.Account, identity.Session:
		default:
			continue
		}
		for _, p := range e.Positions {
			if !strings.HasPrefix(p.File, "bodies/") || p.Key || p.Pointer == "" {
				continue
			}
			i := fileLine(t, din, p.File)
			was, ok := valueAt(bodyAt(t, din, i), p.Pointer)
			if s, isString := was.(string); !ok || !isString || s != p.Notation {
				continue
			}
			now, _ := valueAt(bodyAt(t, dout, i), p.Pointer)
			pseudonym, _ := now.(string)
			if strings.HasPrefix(pseudonym, "<redacted:") {
				continue // a secret by its property, not drawn
			}
			same := func(a, b string) bool {
				if e.Class == identity.MAC || e.Class == identity.UUID {
					return hwid.Hex(a) == hwid.Hex(b)
				}
				return strings.EqualFold(a, b)
			}
			checked[e.Class]++
			if !slices.ContainsFunc(lines, func(l drawnFor) bool {
				return l.class == string(e.Class) && same(l.pseudonym, pseudonym)
			}) {
				t.Errorf("for no %s was %q drawn, which the output holds at %s %s", e.Class, pseudonym, p.File, p.Pointer)
			}
		}
	}
	for _, c := range []identity.Class{identity.Serial, identity.UUID, identity.MAC, identity.IP, identity.Name,
		identity.Account} {
		if checked[c] == 0 {
			t.Errorf("no planted %s stands whole in a body, so the check reads nothing of it", c)
		}
	}
}
