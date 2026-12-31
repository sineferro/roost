// SPDX-License-Identifier: BSD-3-Clause

package machinefile_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/format/scenariofile"
	"github.com/sineferro/roost/testing/testkit"
	"github.com/sineferro/roost/yamlfile"
)

// machine is the head of a machine of one controller, c, and one error form, e.
const machine = "apiVersion: roost/v1\nkind: Machine\nfamily: plain\nstyles: {c: {}}\nerrors: {e: {}}\n"

// root is a machine of its service root alone.
const root = machine + "resources:\n  - {path: /redfish/v1, style: c, body: {Id: r}}\n"

// off is a machine whose host goes off with d dark, with the further resources and the edits, each on a line.
func off(resources, edits string) string {
	return strings.Replace(root, "{c: {}}", "{c: {}, d: {}}\nswitches: [s]", 1) + resources +
		"hostOff: {dark: [d], status: 503, form: e, edits: [" + edits + "]}\n"
}

// jsonOf is v written as JSON, objects in member order.
func jsonOf(v any) string {
	switch v := v.(type) {
	case machinefile.Object:
		var parts []string
		for _, m := range v {
			parts = append(parts, fmt.Sprintf("%q:%s", m.Name, jsonOf(m.Value)))
		}
		return "{" + strings.Join(parts, ",") + "}"
	case []any:
		var parts []string
		for _, e := range v {
			parts = append(parts, jsonOf(e))
		}
		return "[" + strings.Join(parts, ",") + "]"
	case machinefile.Number:
		return string(v)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// said says whether err is in the words of a machine refused: the reader's, whole, and the machine's own.
func said(err error) bool {
	return testkit.YAMLRefused(err.Error()) || strings.HasPrefix(err.Error(), "is not a valid machine: ")
}

// skewed is root with the skew written in the style c.
func skewed(skew string) string { return strings.Replace(root, "c: {}", "c: {skew: "+skew+"}", 1) }

func TestErrorCodes(t *testing.T) {
	m, err := machinefile.Read([]byte(root + "errorCodes: {code: A., messageId: B., message: m}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.ErrorCodes; got != (machinefile.ErrorCodes{Code: "A.", MessageID: "B.", Message: "m"}) {
		t.Errorf("the error codes read as %+v", got)
	}
}

func TestSkewInDurations(t *testing.T) {
	m, err := machinefile.Read([]byte(skewed("{behind: 2s, spread: 1m}")))
	if err != nil {
		t.Fatal(err)
	}
	if s := m.Styles["c"].Skew; s == nil || time.Duration(s.Behind) != 2*time.Second || time.Duration(s.Spread) != time.Minute {
		t.Errorf("the skew read as %+v, want 2s behind, 1m spread", s)
	}
	if m, err = machinefile.Read([]byte(root)); err != nil || m.Styles["c"].Skew != nil {
		t.Errorf("a style with no skew reads as %+v (%v), want none", m.Styles["c"].Skew, err)
	}
}

func TestMachineRefusals(t *testing.T) {
	res := func(r string) string { return machine + "switches: [s]\nresources:\n  - " + r + "\n" }
	ctl := func(c string) string { return strings.Replace(root, "{c: {}}", "{c: "+c+"}", 1) }
	const invalid = "is not a valid machine: "
	_, _, switches, _ := many(17)
	_, _, _, marks := many(9)
	hit := map[string]bool{}
	for _, c := range []struct{ name, body, said string }{
		{"another kind", strings.Replace(root, "Machine", "Family", 1), "is of another kind"},
		{"an unknown field", root + "colour: red\n", "has an unknown field"},
		{"an anchor", root + "identity: &v []\n", "has an anchor"},
		{"no family", strings.Replace(root, "family: plain\n", "", 1), invalid + "/family: a family that is no id"},
		{"a platform tree that is no id", root + "platform: a b\n", invalid + "/platform: a platform tree that is no id"},
		{"the old controllers key", strings.Replace(root, "styles:", "controllers:", 1), "has an unknown field"},
		{"the old ctl key", strings.Replace(root, "style: c", "ctl: c", 1), "has an unknown field"},
		{"the old platformID key", root + "platformID: x\n", "has an unknown field"},
		{"the old refused answer", root + "answers: {refused: {status: 401}}\n", "has an unknown field"},
		{"the old kind of an answer", root + "answers: {unauthorized: {status: 401, kind: e}}\n", "has an unknown field"},
		{"the old kind of a failure", root + "failures: [{path: /redfish/v1/x, status: 404, kind: e}]\n",
			"has an unknown field"},
		{"the old kind of host off", root + "hostOff: {dark: [c], kind: e}\n", "has an unknown field"},
		{"the old kind of a missing answer", root + "answers: {missing: [{under: \"\", kind: e}]}\n", "has an unknown field"},
		{"the old kind of a not modified answer", root + "answers: {notModified: {kind: e, paths: []}}\n",
			"has an unknown field"},
		{"the old skew in seconds", skewed("{seconds: 2}"), "has an unknown field"},
		{"the old skew of the answers", root + "answers: {skew: {behind: 2s, of: [c]}}\n", "has an unknown field"},
		{"a skew naming the styles it covers", skewed("{behind: 2s, of: [c]}"), "has an unknown field"},
		{"a skew in bare numbers", skewed("{behind: 2}"), "has a value of the wrong type"},
		{"a skew behind by a negative", skewed("{behind: -2s}"),
			invalid + "/styles/c/skew/behind: a time that is not whole seconds from 0 up"},
		{"a skew spread by a negative", skewed("{spread: -2s}"),
			invalid + "/styles/c/skew/spread: a time that is not whole seconds from 0 up"},
		{"a skew spread over a fraction of a second", skewed("{spread: 1500ms}"),
			invalid + "/styles/c/skew/spread: a time that is not whole seconds from 0 up"},
		{"a skew behind by a fraction of a second", skewed("{behind: 1500ms}"),
			invalid + "/styles/c/skew/behind: a time that is not whole seconds from 0 up"},
		{"a failure's status in octal", root + "failures: [{path: /redfish/v1/x, status: 0620, form: e}]\n",
			invalid + "/failures/0/status: " + yamlfile.ErrNumber.Error()},
		{"an ETag's digits with an underscore", ctl("{etag: {digits: 1_6}}"), invalid + "/styles/c/etag/digits: " +
			yamlfile.ErrNumber.Error()},
		{"an unauthorized answer's status in octal", root + "answers: {unauthorized: {status: 0401, form: e}}\n",
			invalid + "/answers/unauthorized/status: " + yamlfile.ErrNumber.Error()},
		{"host off's status in octal", root + "hostOff: {dark: [c], status: 0503, form: e}\n",
			invalid + "/hostOff/status: " + yamlfile.ErrNumber.Error()},
		{"a failure of no status", root + "failures: [{path: /redfish/v1/x, form: e}]\n",
			invalid + "/failures/0/status: a status outside 400 to 599, which an error has"},
		{"a failure of a success", root + "failures: [{path: /redfish/v1/x, status: 200, form: e}]\n",
			invalid + "/failures/0/status: a status outside 400 to 599, which an error has"},
		{"a failure past 599", root + "failures: [{path: /redfish/v1/x, status: 600, form: e}]\n",
			invalid + "/failures/0/status: a status outside 400 to 599, which an error has"},
		{"host off of no status", root + "hostOff: {dark: [c], form: e}\n",
			invalid + "/hostOff/status: a status outside 400 to 599, which an error has"},
		{"host off of a status below an error", root + "hostOff: {dark: [c], status: 399, form: e}\n",
			invalid + "/hostOff/status: a status outside 400 to 599, which an error has"},
		{"an unauthorized answer of no status", root + "answers: {unauthorized: {form: e}}\n",
			invalid + "/answers/unauthorized/status: a status outside 100 to 599"},
		{"an unauthorized answer below 100", root + "answers: {unauthorized: {status: 99, form: e}}\n",
			invalid + "/answers/unauthorized/status: a status outside 100 to 599"},
		{"a top answer past 599", root + "answers: {top: {status: 600, form: e}}\n",
			invalid + "/answers/top/status: a status outside 100 to 599"},
		{"the old envelope key", root + "envelope: {code: A., messageId: GeneralError., message: m}\n", "has an unknown field"},
		{"the old verbatim key", root + "verbatim: true\n", "has an unknown field"},
		{"a feature declared", root + "has: [relay]\n", "has an unknown field"},
		{"a switch that is no word", root + "switches: [HUNTER2]\n", invalid + "/switches/0: a switch that is not a word"},
		{"a switch named twice", root + "switches: [s, s]\n", invalid + "/switches/1: a switch named twice"},
		{"an identity not of its class", root + "identity: [{class: mac, value: HUNTER2}]\n",
			invalid + "/identity/0/value: a value that is not of its class"},
		{"an identity of a class there is none of", root + "identity: [{class: bogus, value: x}]\n",
			invalid + "/identity/0/class: a class this build does not know"},
		{"an encoding tyto does not know", ctl("{encoding: zip}"),
			invalid + "/styles/c/encoding: an encoding this build does not know"},
		{"an indent past eight", ctl("{encoding: indented, indent: 9}"), invalid + "/styles/c/indent: an indent outside 1 to 8"},
		{"an indent of none", ctl("{encoding: indented, indent: 0}"), invalid + "/styles/c/indent: an indent outside 1 to 8"},
		{"an indent below none", ctl("{encoding: indented, indent: -1}"),
			invalid + "/styles/c/indent: " + yamlfile.ErrNumber.Error()},
		{"an ETag of no digits", ctl("{etag: {digits: 0}}"), invalid +
			"/styles/c/etag/digits: a number of digits outside 1 to 64"},
		{"an ETag longer than a hash", ctl("{etag: {digits: 65}}"),
			invalid + "/styles/c/etag/digits: a number of digits outside 1 to 64"},
		{"a weak ETag unquoted", ctl("{etag: {digits: 8, weak: true}}"),
			invalid + "/styles/c/etag/weak: a weak ETag that is not quoted"},
		{"a header with no value", ctl("{headers: [[HUNTER2]]}"), invalid + "/styles/c/headers/0: a header of no value"},
		{"a fill that no header knows", ctl("{headers: [[X-A, \"${bogus}\"]]}"),
			invalid + "/styles/c/headers/0/1: a fill that has no value here"},
		{"a fill among other text in a header", ctl("{headers: [[X-A, \"W/${type}\"]]}"),
			invalid + "/styles/c/headers/0/1: a fill that has no value here"},
		{"a known fill among other text in a header", ctl("{headers: [[X-A, \"a ${length} b\"]]}"),
			invalid + "/styles/c/headers/0/1: a fill that has no value here"},
		{"a fill of the etag in a style that has none", ctl("{headers: [[ETag, \"${etag}\"]]}"),
			invalid + "/styles/c/headers/0/1: a fill that has no value here"},
		{"a fill an error form is not given: etag", strings.Replace(root, "errors: {e: {}}",
			"errors: {e: {headers: [[X-A, \"${etag}\"]]}}", 1), invalid + "/errors/e/headers/0/1: a fill that has no value here"},
		{"a fill an error form is not given: allow", strings.Replace(root, "errors: {e: {}}",
			"errors: {e: {headers: [[X-A, \"${allow}\"]]}}", 1), invalid +
			"/errors/e/headers/0/1: a fill that has no value here"},
		{"a fill an error form is not given: link", strings.Replace(root, "errors: {e: {}}",
			"errors: {e: {headers: [[X-A, \"${link}\"]]}}", 1), invalid + "/errors/e/headers/0/1: a fill that has no value here"},
		{"a fill an error form is not given: skewed", strings.Replace(root, "errors: {e: {}}",
			"errors: {e: {headers: [[X-A, \"${skewed}\"]]}}", 1), invalid +
			"/errors/e/headers/0/1: a fill that has no value here"},
		{"a fill in a header put first", root + "answers: {unauthorized: {status: 401, form: e, first: [[X-A, \"${type}\"]]}}\n",
			invalid + "/answers/unauthorized/first/0/1: a fill that has no value here"},
		{"an empty fill", ctl("{headers: [[X-A, \"${}\"]]}"), invalid + "/styles/c/headers/0/1: a fill that has no value here"},
		{"a fill of the wrong case", ctl("{headers: [[X-A, \"${Type}\"]]}"),
			invalid + "/styles/c/headers/0/1: a fill that has no value here"},
		{"a fill in the header of an error form", strings.Replace(root, "errors: {e: {}}",
			"errors: {e: {headers: [[X-A, \"${bogus}\", m]]}}", 1),
			invalid + "/errors/e/headers/0/1: a fill that has no value here"},
		{"a fill in an error argument that is none", root +
			"failures: [{path: /redfish/v1/x, status: 404, form: e, error: {code: A, messageId: GeneralError, args: " +
			"[\"${bogus}\"]}}]\n",
			invalid + "/failures/0/error/args/0: a fill that has no value here"},
		{"a fill among the text of an error argument that is none", root +
			"failures: [{path: /redfish/v1/x, status: 404, form: e, error: {code: A, messageId: GeneralError, args: [\"a " +
			"${bogus} b\"]}}]\n",
			invalid + "/failures/0/error/args/0: a fill that has no value here"},
		{"a fill in the error argument of an answer that is none", root +
			"answers: {unauthorized: {status: 401, form: e, error: {code: A, messageId: GeneralError, args: [x, " +
			"\"${bogus}\"]}}}\n",
			invalid + "/answers/unauthorized/error/args/1: a fill that has no value here"},
		{"a header put first with no value", root + "answers: {unauthorized: {status: 401, form: e, first: [[HUNTER2]]}}\n",
			invalid + "/answers/unauthorized/first/0: a header of no value"},
		{"an error object written as a list", root + "failures: [{path: /redfish/v1/x, status: 404, form: e, error: [A, B]}]\n",
			"has a value of the wrong type"},
		{"an error object with an unknown field", root +
			"failures: [{path: /redfish/v1/x, status: 404, form: e, error: {code: A, messageId: GeneralError, id: C}}]\n",
			"has an unknown field"},
		{"an error of no message", root + "failures: [{path: /redfish/v1/x, status: 404, form: e, error: {code: HUNTER2}}]\n",
			invalid + "/failures/0/error/messageId: an error of no message"},
		{"an error of no code", root + "failures: [{path: /redfish/v1/x, status: 404, form: e, error: {messageId: HUNTER2}}]\n",
			invalid + "/failures/0/error/code: an error of no code"},
		{"a failure in a form not given", root + "failures: [{path: /redfish/v1/x, status: 404, form: page}]\n",
			invalid + "/failures/0/form: an error form the machine does not have"},
		{"host off darkening a controller not had", root + "hostOff: {dark: [relay], status: 503, form: e}\n",
			invalid + "/hostOff/dark/0: a style the machine does not have"},
		{"a controller not had", res("{path: /redfish/v1, style: relay, body: {}}"),
			invalid + "/resources/0/style: a style the machine does not have"},
		{"no body", res("{path: /redfish/v1, style: c}"), invalid + "/resources/0: a resource with no body"},
		{"two bodies", res("{path: /redfish/v1, style: c, body: {}, text: x}"),
			invalid + "/resources/0: a resource with more than one body"},
		{"a schema with no body", res("{path: /redfish/v1, style: c, build: Thing, version: v1_0_0, text: x}"),
			invalid + "/resources/0/build: a schema of a resource that is not a body"},
		{"a schema that is no name", res("{path: /redfish/v1, style: c, build: thing, version: v1_0_0, body: {}}"),
			invalid + "/resources/0/build: a name that no DMTF schema has"},
		{"a version that is no version", res("{path: /redfish/v1, style: c, build: Thing, version: \"1.0\", body: {}}"),
			invalid + "/resources/0/version: a version that is not one a DMTF schema has"},
		{"a collection of no schema", res("{path: /redfish/v1, style: c, collection: {type: a b}}"),
			invalid + "/resources/0/collection/type: a name that no DMTF schema has"},
		{"a switch not had", res("{path: /redfish/v1, style: c, when: [HUNTER2], body: {}}"),
			invalid + "/resources/0/when/0: a condition on a switch the machine does not have"},
		{"a resource whose content type is written empty", res("{path: /redfish/v1, style: c, text: x, contentType: ''}"),
			invalid + "/resources/0/contentType: a content type written empty"},
		{"a resource outside the service", res("{path: /HUNTER2, style: c, text: x}"),
			invalid + "/resources/0/path: a path outside /redfish"},
		{"a resource with a query", res(`{path: "/redfish/v1?x", style: c, text: x}`),
			invalid + "/resources/0/path: a path with a query or a fragment"},
		{"a member outside the service", res("{path: /redfish/v1, style: c, collection: {type: X, members: [/HUNTER2]}}"),
			invalid + "/resources/0/collection/members/0: a path outside /redfish"},
		{"a failure outside the service", root + "failures: [{path: /HUNTER2, status: 404, form: e}]\n",
			invalid + "/failures/0/path: a path outside /redfish"},
		{"an edit outside the service", root +
			"hostOff: {dark: [c], status: 503, form: e, edits: [{path: //x, pointer: /a, value: 1}]}\n",
			invalid + "/hostOff/edits/0/path: a path outside /redfish"},
		{"an edit whose pointer is none", off("", "{path: /redfish/v1, pointer: PowerState, value: 1}"),
			invalid + "/hostOff/edits/0/pointer: no JSON Pointer"},
		{"an edit whose pointer has an escape that is none", off("", "{path: /redfish/v1, pointer: /a~2, value: 1}"),
			invalid + "/hostOff/edits/0/pointer: no JSON Pointer"},
		{"an edit of no pointer and a value that is no body", off("", "{path: /redfish/v1, value: 1}"),
			invalid + "/hostOff/edits/0/pointer: none, for a value that is no whole body"},
		{"a path twice", res("{path: /redfish/v1, style: c, text: x}\n  - {path: /redfish/v1, style: c, when: [s], text: y}"),
			invalid + "/resources/1/path: a path written twice"},
		{"a failure at a resource's path", res("{path: /redfish/v1, style: c, text: x}") +
			"failures: [{path: /redfish/v1, status: 404, form: e}]\n", invalid + "/failures/0/path: a path written twice"},
		{"a boolean in capitals", res("{path: /redfish/v1, style: c, body: {n: True}}"),
			invalid + "/resources/0/body: a boolean not written as JSON writes it"},
		{"a hex number", res("{path: /redfish/v1, style: c, body: {n: 0x10}}"),
			invalid + "/resources/0/body: a number not written as JSON writes it"},
		{"a signed number", res("{path: /redfish/v1, style: c, body: {n: +1}}"),
			invalid + "/resources/0/body: a number not written as JSON writes it"},
		{"a bare fraction", res("{path: /redfish/v1, style: c, body: {n: .5}}"),
			invalid + "/resources/0/body: a number not written as JSON writes it"},
		{"an edit's number not JSON's", root + "hostOff: {dark: [c], status: 503, form: e, edits: [{path: /redfish/v1, " +
			"pointer: /a, value: 0x1}]}\n", invalid + "/hostOff/edits/0/value: a number not written as JSON writes it"},
		{"a body that is no object", res("{path: /redfish/v1, style: c, body: [HUNTER2]}"),
			invalid + "/resources/0/body: a body that is not an object"},
		{"17 switches", switches, invalid + "/switches: more than 16 switches"},
		{"9 marks", marks, invalid + "/resources/0/marks: more than 8 marks"},
		{"a failure's body over 4 KiB", root + "failures: [{path: /redfish/v1/x, status: 404, form: e, body: " +
			strings.Repeat("b", 4<<10+1) + "}]\n", invalid + "/failures/0/body: a body over 4 KiB"},
		{"an error code over 256 bytes", root + "errorCodes: {code: " + strings.Repeat("c", 257) + "}\n",
			invalid + "/errorCodes/code: a text over 256 bytes"},
		{"a second mark over 256 bytes", res("{path: /redfish/v1, style: c, text: x, " +
			"marks: [a, " + strings.Repeat("m", 257) + "]}"),
			invalid + "/resources/0/marks/1: a text over 256 bytes"},
		{"a header of no name", ctl("{headers: [[X, a], [\"\", a]]}"), invalid + "/styles/c/headers/1/0: a header of no name"},
		{"a header whose name is of two words", ctl("{headers: [[X, a], [OData Version, a]]}"),
			invalid + "/styles/c/headers/1: a header that is not a name and a value on one line"},
		{"a header of two lines", root + "answers: {top: {status: 501, form: e, first: [[X, \"a\\nY: b\"]]}}\n",
			invalid + "/answers/top/first/0: a header that is not a name and a value on one line"},
		{"a content type of two lines", ctl("{contentType: \"a\\nb\"}"),
			invalid + "/styles/c/contentType: a text that is no header's value on one line"},
		{"an Allow of two lines", res("{path: /redfish/v1, style: c, text: x, allow: \"GET\\r\"}"),
			invalid + "/resources/0/allow: a text that is no header's value on one line"},
		{"a header of two marks", ctl("{headers: [[X, a, m, n]]}"),
			invalid + "/styles/c/headers/0: a header of more texts than it has here"},
		{"a header put first with a mark", root + "answers: {top: {status: 501, form: e, first: [[X, a, m]]}}\n",
			invalid + "/answers/top/first/0: a header of more texts than it has here"},
		{"a missing answer in a form not given", root + "answers: {missing: [{form: e}, {form: HUNTER2}]}\n",
			invalid + "/answers/missing/1/form: an error form the machine does not have"},
		{"a not modified answer in a form not given", root + "answers: {notModified: {form: HUNTER2}}\n",
			invalid + "/answers/notModified/form: an error form the machine does not have"},
		{"two faults under one map", strings.Replace(root, "{c: {}}", "{c: {}, b: {indent: 9}, a: {encoding: zip}}", 1),
			invalid + "/styles/a/encoding: an encoding this build does not know"},
		{"a member named by a list", res("{path: /redfish/v1, style: c, body: {[HUNTER2]: 1}}"),
			invalid + "/resources/0/body: a member name that is not text"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := machinefile.Read([]byte(c.body))
			if err == nil || !testkit.Says(err.Error(), c.said) || !said(err) {
				t.Errorf("Read = %v, want %q", err, c.said)
			}
			hit[testkit.Unplaced(c.said)] = true
		})
	}
	// Every cause the checks give is one a row above meets.
	for _, cause := range testkit.Causes(t, "valid.go", "read.go") {
		if !hit[invalid+cause] {
			t.Errorf("no row refuses a machine with %q", cause)
		}
	}
	t.Run("the fills each place knows read, in a header and in an error argument", func(t *testing.T) {
		var heads, forms []string
		for _, f := range []string{"type", "length", "etag", "allow", "link", "date", "skewed"} {
			heads = append(heads, "[X-"+f+", \"${"+f+"}\"]")
		}
		for _, f := range []string{"type", "length", "date"} {
			forms = append(forms, "[X-"+f+", \"${"+f+"}\", m]")
		}
		body := strings.Replace(root, "c: {}", "c: {etag: {digits: 8}, headers: ["+strings.Join(heads, ", ")+
			", [X-Text, \"$ {bogus} {type}\"]]}", 1)
		body = strings.Replace(body, "errors: {e: {}}", "errors: {e: {headers: ["+strings.Join(forms, ", ")+"]}}", 1) +
			"failures: [{path: /redfish/v1/x, status: 404, form: e, error: {code: A, messageId: GeneralError, " +
			"args: [\"${path}\", \"at ${path} and ${path}\", \"$ {bogus}\", \"${\", \"{path}\"]}}]\n"
		if _, err := machinefile.Read([]byte(body)); err != nil {
			t.Errorf("Read = %v", err)
		}
	})
	t.Run("an answer, a failure and host off at the bounds of their statuses read", func(t *testing.T) {
		body := root + "answers: {unauthorized: {status: 100, form: e}, top: {status: 599, form: e}}\n" +
			"failures: [{path: /redfish/v1/x, status: 400, form: e}, {path: /redfish/v1/y, status: 599, form: e}]\n" +
			"hostOff: {dark: [c], status: 400, form: e}\n"
		if _, err := machinefile.Read([]byte(body)); err != nil {
			t.Error(err)
		}
		if _, err := machinefile.Read([]byte(strings.Replace(body, "hostOff: {dark: [c], status: 400",
			"hostOff: {dark: [c], status: 599", 1))); err != nil {
			t.Error(err)
		}
	})
	t.Run("an ETag of the fewest digits and one of the most read", func(t *testing.T) {
		for _, n := range []int{1, 64} {
			if _, err := machinefile.Read([]byte(ctl(fmt.Sprintf("{etag: {digits: %d}}", n)))); err != nil {
				t.Errorf("%d digits: %v", n, err)
			}
		}
	})
	t.Run("one path under conditions no variant meets together reads", func(t *testing.T) {
		body := res("{path: /redfish/v1, style: c, when: [s], text: x}\n"+
			"  - {path: /redfish/v1, style: c, when: [\"!s\"], text: y}") +
			"failures: [{path: /redfish/v1/x, status: 404, form: e, when: [s]}]\n" +
			"hostOff: {dark: [c], status: 503, form: e}\n"
		if _, err := machinefile.Read([]byte(strings.Replace(body, "  - {path: /redfish/v1, style: c, when: [\"!s\"], text: y}",
			"  - {path: /redfish/v1/x, style: c, when: [\"!s\"], text: y}", 1))); err != nil {
			t.Errorf("a resource and a failure in no variant together: %v", err)
		}
		if _, err := machinefile.Read([]byte(body)); err != nil {
			t.Errorf("one path in two variants: %v", err)
		}
	})
}

// many is a machine of n resources, n failures, n switches and n marks, each its own.
func many(n int) (resources, failures, switches, marks string) {
	var rs, fs, ss, ms []string
	for i := range n {
		rs = append(rs, fmt.Sprintf("  - {path: /redfish/v1/R%d, style: c, text: x}\n", i))
		fs = append(fs, fmt.Sprintf("  - {path: /redfish/v1/F%d, status: 404, form: e}\n", i))
		ss = append(ss, fmt.Sprintf("s%d", i))
		ms = append(ms, fmt.Sprintf("m%d", i))
	}
	return machine + "resources:\n" + strings.Join(rs, ""), root + "failures:\n" + strings.Join(fs, ""),
		root + "switches: [" + strings.Join(ss, ", ") + "]\n",
		machine + "resources:\n  - {path: /redfish/v1, style: c, text: x, marks: [" + strings.Join(ms, ", ") + "]}\n"
}

// Each count is met by a machine at it, and refused one past it, at the real bounds but for a file's nodes.
func TestMachineBounds(t *testing.T) {
	const invalid = "is not a valid machine: "
	reads := func(t *testing.T, at, past, said string) {
		t.Helper()
		if _, err := machinefile.Read([]byte(at)); err != nil {
			t.Errorf("at the bound: %v", err)
		}
		if _, err := machinefile.Read([]byte(past)); !testkit.Says(fmt.Sprint(err), said) {
			t.Errorf("one past: %v, want %q", err, said)
		}
	}
	t.Run("a file at the byte bound reads; one a byte longer is refused", func(t *testing.T) {
		// Lowered, as the nodes are below; TestMachineDefaults pins the bound itself.
		defer machinefile.SetLimits(machinefile.Limits{File: 1 << 20})()
		reads(t, testkit.Pad(root, 1<<20), testkit.Pad(root, 1<<20+1), "is over the byte limit")
	})
	t.Run("a file's nodes at the bound read; one more is refused", func(t *testing.T) {
		// Lowered, as reading millions of nodes takes seconds; TestMachineDefaults pins the bound itself.
		defer machinefile.SetLimits(machinefile.Limits{Nodes: 64 << 10})()
		reads(t, testkit.MachineOfNodes(t, 64<<10), testkit.MachineOfNodes(t, 64<<10+1), "takes the nodes over their limit")
	})
	t.Run("a mapping of 16384 entries reads; one of 16385 is refused", func(t *testing.T) {
		t.Parallel()
		wide := func(n int) string {
			var b strings.Builder
			for i := range n {
				fmt.Fprintf(&b, "k%d: 1, ", i)
			}
			return machine + "resources:\n  - {path: /redfish/v1, style: c, body: {" + b.String() + "}}\n"
		}
		reads(t, wide(16<<10), wide(16<<10+1), "has a mapping or sequence too wide")
	})
	t.Run("a body 64 deep reads; one 65 deep is refused", func(t *testing.T) {
		t.Parallel()
		nested := func(depth int) string {
			// The document, its mapping, the resources, the resource and its body are levels 0 to 4.
			body := "{}"
			for range depth - 4 {
				body = "{a: " + body + "}"
			}
			return machine + "resources:\n  - {path: /redfish/v1, style: c, body: " + body + "}\n"
		}
		reads(t, nested(64), nested(65), "is nested too deep")
	})
	t.Run("16384 resources read; 16385 are refused", func(t *testing.T) {
		t.Parallel()
		at, _, _, _ := many(16 << 10)
		past, _, _, _ := many(16<<10 + 1)
		reads(t, at, past, "has a mapping or sequence too wide")
	})
	t.Run("16384 failures read; 16385 are refused", func(t *testing.T) {
		t.Parallel()
		_, at, _, _ := many(16 << 10)
		_, past, _, _ := many(16<<10 + 1)
		reads(t, at, past, "has a mapping or sequence too wide")
	})
	_, _, at, _ := many(16)
	_, _, past, _ := many(17)
	t.Run("16 switches read; 17 are refused", func(t *testing.T) {
		reads(t, at, past, invalid+"/switches: more than 16 switches")
	})
	_, _, _, at = many(8)
	_, _, _, past = many(9)
	t.Run("8 marks read; 9 are refused", func(t *testing.T) {
		reads(t, at, past, invalid+"/resources/0/marks: more than 8 marks")
	})
	t.Run("an error form's body of 4 KiB reads; one a byte longer is refused", func(t *testing.T) {
		form := func(n int) string {
			return strings.Replace(root, "errors: {e: {}}", "errors: {e: {body: "+strings.Repeat("b", n)+"}}", 1)
		}
		reads(t, form(4<<10), form(4<<10+1), invalid+"/errors/e/body: a body over 4 KiB")
	})
	t.Run("an error argument of 256 bytes reads; one of 257 is refused", func(t *testing.T) {
		failure := func(n int) string {
			return root +
				"failures: [{path: /redfish/v1/x, status: 404, form: e, error: {code: C, messageId: GeneralError, args: [" +
				strings.Repeat("a", n) + "]}}]\n"
		}
		reads(t, failure(256), failure(257), invalid+"/failures/0/error/args/0: a text over 256 bytes")
		answer := func(n int) string {
			return root + "answers: {top: {status: 501, form: e, error: {code: C, messageId: GeneralError, args: [" +
				strings.Repeat("a", n) + "]}}}\n"
		}
		reads(t, answer(256), answer(257),
			invalid+"/answers/top/error/args/0: a text over 256 bytes")
	})
	t.Run("a header value of 256 bytes reads; one of 257 is refused", func(t *testing.T) {
		head := func(n int) string {
			return strings.Replace(root, "{c: {}}", "{c: {headers: [[X, "+strings.Repeat("v", n)+"]]}}", 1)
		}
		reads(t, head(256), head(257), invalid+"/styles/c/headers/0/1: a text over 256 bytes")
	})
	t.Run("a short field of 256 bytes reads; one of 257 is refused", func(t *testing.T) {
		allow := func(n int) string {
			return machine + "resources:\n  - {path: /redfish/v1, style: c, text: x, allow: " + strings.Repeat("G", n) + "}\n"
		}
		reads(t, allow(256), allow(257), invalid+"/resources/0/allow: a text over 256 bytes")
	})
}

// The bounds a machine is read within, as the roost reference states them.
func TestDefaults(t *testing.T) {
	want := machinefile.Limits{File: 32 << 20, Nodes: 2 << 20, Width: 16 << 10}
	if got := machinefile.DefaultLimits(); got != want {
		t.Errorf("machine bounds = %+v, want %+v", got, want)
	}
}

// A value left empty in a flow mapping is null, in a machine's body as in a scenario's: the two read one text alike.
func TestNullLeftEmptyAlike(t *testing.T) {
	const empty = "{Status: {Health: }}"
	m, err := machinefile.Read([]byte(machine + "resources:\n  - {path: /redfish/v1, style: c, body: " + empty + "}\n"))
	if err != nil {
		t.Fatal(err)
	}
	x, err := m.Expand(nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := scenariofile.Read([]byte("apiVersion: roost/v1\nkind: Scenario\nsteps:\n  - session:\n      login: admin\n" +
		"      requests:\n        - {method: PATCH, path: /redfish/v1, body: " + empty + "}\n"))
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"Status":{"Health":null}}`
	if got := jsonOf(x.Resources[0].Body); got != want {
		t.Errorf("the machine's body reads %s, want %s", got, want)
	}
	if got := jsonOf(s.Steps[0].Session.Requests[0].Body.V); got != want {
		t.Errorf("the scenario's body reads %s, want %s", got, want)
	}
}
