// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/characterize"
	"github.com/sineferro/roost/testing/authortest"
	"github.com/sineferro/roost/testing/machines"
)

// fragment is one proposal as printed.
type fragment = authortest.Printed

const (
	ownHead   = authortest.OwnHead
	twiceHead = authortest.TwiceHead
	otherHead = authortest.OtherHead
)

var fragments, of = authortest.ReadPrinted, authortest.Of

// stating is the roost at dir with these lines in the plain family's defaults.
func stating(t *testing.T, dir, lines string) string {
	t.Helper()
	authortest.Edit(t, dir, "families/plain.yaml", "defaults:\n", "defaults:\n"+lines)
	return dir
}

// named is what Propose prints of the class for the capture name of the roost at dir.
func named(t *testing.T, dir, name, class string) []fragment {
	t.Helper()
	return of(fragments(t, printed(t, dir, name)), class)
}

// printed is what Propose prints for the capture name of the roost at dir.
func printed(t *testing.T, dir, name string) string {
	t.Helper()
	all, err := characterize.Propose(characterize.Request{Roost: dir, Capture: name})
	if err != nil {
		t.Fatalf("Propose = %v", err)
	}
	return all[0].Text()
}

// A prefix and an envelope are read over the error bodies of every capture of the family, the unauthorised answer's
// among them, and proposed only where all of them agree.
func TestFamilyErrors(t *testing.T) {
	t.Parallel()
	t.Run("T-ROOST-126", func(t *testing.T) {
		// beside is dir with the capture other of the plain machine made with the changes.
		beside := func(t *testing.T, dir string, changes ...machines.Change) string {
			authortest.Probed(t, dir, machines.Crafted(t, changes...), "plain", "other")
			return dir
		}
		at := func(t *testing.T, dir, capture, pointer string) []fragment {
			all, err := characterize.Propose(characterize.Request{Roost: dir, Capture: capture})
			if err != nil {
				t.Fatalf("Propose = %v", err)
			}
			return slices.DeleteFunc(of(fragments(t, all[0].Text()), characterize.ErrorForm), func(f fragment) bool {
				return !strings.HasPrefix(f.At, pointer)
			})
		}
		other := machines.Replace("machines/plain.yaml", "{code: Base.1.4.0.,", "{code: Base.1.5.0.,")
		t.Run("a prefix the captures of the family differ in is judged with what each shows, and none proposed",
			func(t *testing.T) {
				dir := beside(t, authortest.ProbedRoost(t, "plain"), other)
				got := at(t, dir, "cap", "/defaults/errors/code")
				if len(got) != 1 || got[0].YAML != "" || len(got[0].Judgements) != 1 ||
					!strings.Contains(got[0].Judgements[0], "Base.1.4.0. in 2, Base.1.5.0. in 2") {
					t.Errorf("proposals %+v, want the code judged, its prefixes counted", got)
				}
				if ids := at(t, dir, "cap", "/defaults/errors/messageId"); len(ids) != 1 ||
					ids[0].YAML != "value: Base.1.4.\nfrom: capture\n" {
					t.Errorf("proposals %+v, want the message id the captures agree on", ids)
				}
			})
		t.Run("a provisional prefix every capture shows is proposed from the capture, the same whichever is named",
			func(t *testing.T) {
				dir := stating(t, beside(t, authortest.ProbedRoost(t, "plain"), machines.Replace("machines/plain.yaml",
					"/redfish/v1/Systems/1/LogServices, status: 500", "/redfish/v1/Systems/1/LogServices, status: 503")),
					"  errors:\n    code: {value: Base.1.4.0., from: provisional}\n")
				for _, name := range []string{"cap", "other"} {
					got := at(t, dir, name, "/defaults/errors/code")
					if len(got) != 1 || got[0].At != "/defaults/errors/code/from" || got[0].YAML != "capture\n" {
						t.Errorf("%s: proposals %+v, want the code's from replaced", name, got)
					}
				}
			})
		t.Run("a message of another registry than the code's is left out of the prefix, and counted", func(t *testing.T) {
			dir := authortest.ProbedRoost(t, "plain", machines.Replace("machines/plain.yaml",
				"status: 500, form: error, error: {code: GeneralError, messageId: InternalError}}",
				`status: 500, form: error, body: '{"error":{"code":"Base.1.4.0.GeneralError","message":"x",`+
					`"@Message.ExtendedInfo":[{"MessageId":"Lead.1.0.Note"},{"MessageId":"Base.1.4.InternalError"}]}}'}`))
			ids := at(t, dir, "cap", "/defaults/errors/messageId")
			if len(ids) != 1 || ids[0].YAML != "value: Base.1.4.\nfrom: capture\n" || len(ids[0].Judgements) != 1 ||
				!strings.HasPrefix(ids[0].Judgements[0], "1 message ids of another registry") {
				t.Errorf("proposals %+v, want the code's registry's prefix, the other id counted", ids)
			}
			env := at(t, dir, "cap", "/defaults/errors/envelope")
			if len(env) != 1 || env[0].YAML != "" || !slices.Equal(env[0].Needs, []string{"error-envelope"}) ||
				len(env[0].Judgements) != 1 || !strings.HasPrefix(env[0].Judgements[0], "1 of 2 error bodies carry more") {
				t.Errorf("proposals %+v, want the envelope judged, the bodies of several messages counted", env)
			}
		})
	})
}

// What is read over the family is read the same whichever capture is named: an answer with a broken body or none to form,
// and a capture with no image, are judged, never taken for another.
func TestFamilyReads(t *testing.T) {
	t.Parallel()
	t.Run("T-ROOST-131", func(t *testing.T) {
		const at = "/defaults/sessions/unauthorized"
		t.Run("a broken answer of one capture is judged by count, and the others proposed the same whichever is named",
			func(t *testing.T) {
				dir := authortest.AnsweringAll(t, [3]string{"cap", "L1", ownHead}, [3]string{"l2", "L2", ownHead})
				authortest.AnsweringWith(t, dir, "b", "L3", ownHead, `{"a":1,"a":1}`)
				want := ""
				for _, name := range []string{"cap", "b"} {
					fs := named(t, dir, name, characterize.AnswerForm)
					i := slices.IndexFunc(fs, func(f fragment) bool { return f.At == at })
					if i < 0 || fs[i].YAML == "" || !slices.ContainsFunc(fs[i].Judgements, func(j string) bool {
						return strings.HasPrefix(j, "1 captures of the family answer with a broken body (duplicate-name)")
					}) || authortest.YAMLOf(fs, characterize.AnswerForm, "/images") != "" || want != "" && fs[i].YAML != want {
						t.Errorf("%s: proposals %+v, want the form the others show, the broken one counted", name, fs)
					}
					want = fs[i].YAML
				}
			})
		t.Run("captures that differ, one of them of no image the key reads, are judged: the key comes first",
			func(t *testing.T) {
				dir := authortest.AnsweringAll(t, [3]string{"cap", "L1", ownHead}, [3]string{"x", "X1", twiceHead})
				fs := named(t, dir, "cap", characterize.AnswerForm)
				i := slices.IndexFunc(fs, func(f fragment) bool { return f.At == at })
				if i < 0 || fs[i].YAML != "" || len(fs[i].Judgements) != 1 ||
					!strings.HasSuffix(fs[i].Judgements[0], "propose the image key first") {
					t.Errorf("proposals %+v, want the answer judged until the key reads every image", fs)
				}
			})
		t.Run("a body with no form is a form apart from an empty one", func(t *testing.T) {
			dir := authortest.AnsweringAll(t, [3]string{"cap", "L1", ownHead})
			authortest.AnsweringWith(t, dir, "h", "L2", ownHead, "<html>no</html>")
			fs := named(t, dir, "cap", characterize.AnswerForm)
			i := slices.IndexFunc(fs, func(f fragment) bool { return f.At == at })
			if i < 0 || fs[i].YAML != "" || len(fs[i].Judgements) != 1 ||
				!strings.HasPrefix(fs[i].Judgements[0], "2 forms of the answer are each shown by 1 images") {
				t.Errorf("proposals %+v, want two forms, tied", fs)
			}
		})
		t.Run("a header whose value is not read of the captures is not judged where they differ in it", func(t *testing.T) {
			cached := func(v string) string {
				return `[Content-Length, "${length}"], [Cache-Control, ` + v + `], [Date, "${date}"]`
			}
			dir := authortest.AnsweringAll(t, [3]string{"cap", "L1", cached("no-cache")})
			authortest.AnsweringWith(t, dir, "j", "L2", cached("no-store"), `{"a":1}`)
			authortest.Edit(t, dir, "families/levels.yaml", "defaults:\n", "defaults:\n  sessions:\n    unauthorized: "+
				"{value: {status: 401, headers: [[Date, lab], [Cache-Control, private], [Content-Length, \"0\"]]}, "+
				"from: manual}\n")
			fs := named(t, dir, "cap", characterize.HeaderOrder)
			i := slices.IndexFunc(fs, func(f fragment) bool { return f.At == at+"/value/headers" })
			if i < 0 || fs[i].YAML != "- [Content-Length, \"0\"]\n- [Cache-Control, private]\n- [Date, lab]\n" ||
				slices.ContainsFunc(fs[i].Judgements,
					func(j string) bool { return strings.Contains(j, " differs over ") }) {
				t.Errorf("proposals %+v, want the stated values in the captures' order, none judged as differing", fs)
			}
		})
		t.Run("captures read as the baseline are each read alone", func(t *testing.T) {
			dmtf := machines.Replace("machines/plain.yaml", "\nfamily: plain\n", "\nfamily: dmtf\n")
			dir := authortest.ProbedRoost(t, "plain", dmtf)
			authortest.Probed(t, dir, machines.Crafted(t, dmtf, machines.Replace("machines/plain.yaml",
				"{code: Base.1.4.0.,", "{code: Base.1.5.0.,")), "plain", "other")
			fs := fragments(t, printed(t, dir, "cap"))
			if got := authortest.YAMLOf(fs, characterize.ErrorForm, "/defaults/errors/code"); got !=
				"value: Base.1.4.0.\nfrom: capture\n" {
				t.Errorf("code proposed %q, want the capture's own", got)
			}
		})
	})
}
