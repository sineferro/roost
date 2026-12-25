// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/sineferro/roost/internal/record"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/testing/testkit"
)

const biosRegistry = "/redfish/v1/Registries/RvBios.json"

// bootRegistry is an attribute registry whose one attribute lists text as what a boot option is called.
func bootRegistry(text string) string {
	return `{"@odata.type": "#AttributeRegistry.v1_3_0.AttributeRegistry", "Id": "RvBios.1.0.0", "RegistryEntries":` +
		` {"Attributes": [{"AttributeName": "RvBoot1", "Value": [{"ValueName": ` + quoted(text) + `}]}]}}`
}

// An original that a resource gives is replaced in a registry and in a schema too, and what is written there is no finding of
// either tool; one that only the document holds stays there and is a finding of both, in a pseudonym's form or not.
func TestPseudonymsInVerbatimDocuments(t *testing.T) {
	t.Parallel()
	const (
		uuid = "3c2b1a0f-4e5d-4c6b-8a79-0f1e2d3c4b5a"
		wwn  = "3c2b1a0f4e5d4c6b8a790f1e2d3c4b5a"
	)
	unit := jsonAt(sys, `{"MACAddress": "0E:11:22:33:44:55", "UUID": "`+uuid+`", "SerialNumber": "`+wwn+`",`+
		` "HostName": "rvboothost7", "IPv4Address": "203.0.113.77", "IPv6Address": "2001:db9:4::77",`+
		` "EmailAddress": "ops.lead@corp.rvacme.net"}`)
	for _, c := range []struct {
		name, original string
		held           bool // a resource holds it too
		matcher        string
	}{
		{"a MAC", "0E:11:22:33:44:55", true, ""},
		{"a MAC written otherwise", "0e-11-22-33-44-55", true, ""},
		{"a UUID", uuid, true, ""},
		{"a serial of hex digits", wwn, true, ""},
		{"a name", "rvboothost7", true, ""},
		{"an IPv4 address", "203.0.113.77", true, ""},
		{"an IPv6 address", "2001:db9:4::77", true, ""},
		{"a mail address", "ops.lead@corp.rvacme.net", true, ""},
		{"a MAC of its own", "0E:11:22:33:44:56", false, "mac"},
		{"a MAC of its own in a pseudonym's form", "0E:11:22:5A:44:56", false, "mac"},
		{"a UUID of its own", "3c2b1a0f-4e5d-4c6b-8a79-0f1e2d3c4b5b", false, "uuid"},
		{"an address of its own", "198.18.7.9", false, "ipv4"},
	} {
		for doc, at := range map[string]served{
			"an attribute registry": jsonAt(biosRegistry, bootRegistry("UEFI: PXE IPv4 - "+c.original)),
			"a schema that is no JSON": {"/redfish/v1/Schemas/RvBoot.xml", "<x>boot " + c.original + "</x>",
				[][2]string{{"Content-Type", "application/xml"}}},
		} {
			t.Run(c.name+" in "+doc, func(t *testing.T) {
				t.Parallel()
				out, report, r, v := checked(t, small(t, nil, unit, at))
				left := strings.Contains(string(bodyFor(t, out, at.url)), c.original)
				if c.held && (left || len(report.Findings) > 0 || r.code != 0 || v.code != 0) {
					t.Errorf("left %v, sanitize %d with %+v, verify %d (%s); want it replaced and both clean", left, r.code,
						report.Findings, v.code, v.stderr)
				}
				if got := scanned(report, fileOf(t, out, at.url), c.matcher); !c.held && (!left || len(got) != 1 ||
					r.code != 1 || v.code != 1) {
					t.Errorf("left %v, sanitize %d with %+v, verify %d; want one finding of it by both", left, r.code,
						report.Findings, v.code)
				}
			})
		}
	}
	t.Run("a MAC in a trace's registry", func(t *testing.T) {
		t.Parallel()
		r, out, _ := handled(t, []handLine{get(sys, 200, jsonType, unit.body),
			get(biosRegistry, 200, jsonType, bootRegistry("PXE - 0E:11:22:33:44:55"))})
		if r.code != 0 {
			t.Errorf("exit %d with %+v; want the pseudonym written there no finding", r.code, reportAt(t, out).Findings)
		}
	})
}

// With no list of the pseudonyms, an address in the form of one is a finding in a schema or a registry, whose words say that the
// report would tell, and none in the resource beside it.
func TestUnlistedPseudonymsInVerbatimDocuments(t *testing.T) {
	t.Parallel()
	const told = `at %q: an address in a pseudonym's form, which the report would tell from an original` + "\n"
	unit := jsonAt(sys, `{"MACAddress": "0E:11:22:33:44:55"}`)
	for name, c := range map[string]struct {
		at      served
		pointer string
	}{
		"an attribute registry": {jsonAt(biosRegistry, bootRegistry("PXE - 0E:11:22:33:44:55")),
			"/RegistryEntries/Attributes/0/Value/0/ValueName"},
		"a schema that is no JSON": {served{"/redfish/v1/Schemas/RvBoot.xml", "<x>boot 0E:11:22:33:44:55</x>",
			[][2]string{{"Content-Type", "application/xml"}}}, ""},
	} {
		for report, lose := range map[string]func(*testing.T, string){
			"no report": func(t *testing.T, file string) { testkit.Must(t, os.Remove(file)) },
			"a report with no list": func(t *testing.T, file string) {
				writtenFile(t, file, bytes.Replace(readFile(t, file), []byte(`"macs"`), []byte(`"older"`), 1))
			},
		} {
			t.Run(name+" with "+report, func(t *testing.T) {
				t.Parallel()
				out, _ := sanitized(t, small(t, nil, unit, c.at), testKey)
				lose(t, defaultReport(out))
				v := runVerify(t, "--in", out)
				if want := fmt.Sprintf(told, c.pointer); v.code != 1 || strings.Count(v.stderr, "finding in") != 1 ||
					!strings.Contains(v.stderr, want) || !strings.Contains(v.stderr, "whether the 1 addresses") {
					t.Errorf("exit %d (%s); want the document's address alone found, as %q", v.code, v.stderr, want)
				}
			})
		}
	}
	t.Run("a trace's registry", func(t *testing.T) {
		t.Parallel()
		_, out, _ := handled(t, []handLine{get(sys, 200, jsonType, unit.body),
			get(biosRegistry, 200, jsonType, bootRegistry("PXE - 0E:11:22:33:44:55"))})
		var stderr bytes.Buffer
		code := exit.Code(record.Verify(t.Context(), record.Env{Stdout: &stderr, Stderr: &stderr}, nil, []string{out}))
		if want := fmt.Sprintf(told, "/RegistryEntries/Attributes/0/Value/0/ValueName"); code != 1 ||
			strings.Count(stderr.String(), "mac finding in") != 1 || !strings.Contains(stderr.String(), want) {
			t.Errorf("exit %d (%s); want the registry's address alone found, as %q", code, &stderr, want)
		}
	})
}

// A member name is never rewritten, so one in a pseudonym's form is an original, whatever is known of those written.
func TestMemberNamesInAPseudonymsForm(t *testing.T) {
	t.Parallel()
	for name, url := range map[string]string{"a resource": sys, "a schema": shapeSchema} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := small(t, nil, jsonAt(url, `{"eth 0E:11:22:5A:44:59": 1, "5a5a5a5a-4e5d-4c6b-8a79-0f1e2d3c4b5a": 2}`))
			if v := runVerify(t, "--in", in); v.code != 1 || strings.Count(v.stderr, "finding in") != 2 {
				t.Errorf("exit %d (%s); want both names", v.code, v.stderr)
			}
		})
	}
}

// A name under a member that a rule reads as a machine's or an account's is a finding of both tools in a document served where
// schemas and registries are, but for the words by which a schema tells of the property that they define.
func TestNamesInVerbatimDocuments(t *testing.T) {
	t.Parallel()
	const (
		file     = "/redfish/v1/JsonSchemas/RvThing.v1_0_0.json"
		registry = "/redfish/v1/Registries/RvNet.json"
		host     = "/<match>/<match>/<match>/HostName" // where defined has its members
	)
	schema := func(members string) string { return `{"$schema": "https://schemas.example/v1.json", ` + members + `}` }
	defined := func(members string) string {
		return schema(`"definitions": {"RvThing": {"properties": {"HostName": ` + members + `}}}`)
	}
	for _, c := range []struct {
		name, url, body, at string // at is where the one finding is, empty for none
	}{
		{"what a schema says of a property", file, defined(`{"description": "The host name of rvthing.", "longDescription":` +
			` "Rvthing shall hold it.", "type": ["string", "null"], "$ref": "#/definitions/RvName", "versionAdded": "v1_2_0",` +
			` "enumDescriptions": {"RvBare": "A machine alone."}}`), ""},
		{"what a schema says deeper of a property", file, defined(`{"anyOf": [{"$ref": "#/definitions/RvName"}], "items":` +
			` {"pattern": "^rv.*$"}, "patternProperties": {"^x": {"description": "Rvthing."}}}`), ""},
		{"what a schema says of an action's parameter", file, schema(`"definitions": {"RvSet": {"parameters": {"UserName":` +
			` {"description": "The rv account."}}}}`), ""},
		{"a value an enum gives", file, defined(`{"enum": ["rvhost77"]}`), host + "/<match>/0"},
		{"a default a schema gives", file, defined(`{"default": "rvhost77"}`), host + "/<match>"},
		{"a text in place of a property's schema", file, defined(`"rvhost77"`), host},
		{"a text's word holding an object", file, defined(`{"title": {"x": "rvhost77"}}`), host + "/title/<match>"},
		{"an enum's notes holding objects", file, defined(`{"enumDescriptions": {"RvBare": {"x": "rvhost77"}}}`),
			host + "/enumDescriptions/<match>/<match>"},
		{"an enum's notes as a list", file, defined(`{"enumDescriptions": ["rvhost77"]}`), host + "/enumDescriptions/0"},
		{"schemas by name as a list", file, defined(`{"properties": [{"description": "rvhost77"}]}`),
			host + "/<match>/0/<match>"},
		{"a list of schemas by name", file, defined(`{"anyOf": {"x": {"description": "rvhost77"}}}`),
			host + "/<match>/<match>/<match>"},
		{"a list in place of a property's schema", file, defined(`[{"description": "rvhost77"}]`), host + "/0/<match>"},
		{"a name beside a schema's words", file, schema(`"title": "RvThing", "HostName": "rvhost77"`), "/HostName"},
		{"what describes a name beside a schema's words", file, schema(`"HostName": {"description": "rvhost77"}`),
			"/HostName/<match>"},
		{"a schema's words in a resource", file, `{"$schema": "x", "@odata.id": "` + file + `", "properties": {"HostName":` +
			` {"description": "rvhost77"}}}`, "/<match>/HostName/<match>"},
		{"a schema's words in a document that names no schema", file, `{"properties": {"HostName": {"description": "rvhost77"}}}`,
			"/<match>/HostName/<match>"},
		{"a resource where schemas are", file, `{"@odata.id": "/redfish/v1/Managers/1", "HostName": "rvhost77"}`, "/HostName"},
		{"a name beside a registry's messages", registry, `{"@odata.type": "#MessageRegistry.v1_6_0.MessageRegistry",` +
			` "HostName": "rvhost77"}`, "/HostName"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out, report, r, v := checked(t, small(t, nil, jsonAt(c.url, c.body)))
			if string(bodyFor(t, out, c.url)) != c.body {
				t.Fatal("the document changed")
			}
			if c.at == "" {
				if len(report.Findings) > 0 || r.code != 0 || v.code != 0 {
					t.Errorf("sanitize %d with %+v, verify %d (%s); want both clean", r.code, report.Findings, v.code, v.stderr)
				}
				return
			}
			got := scanned(report, fileOf(t, out, c.url), "ruled")
			if len(got) != 1 || got[0].Pointer != c.at || got[0].Context != "<match>" || r.code != 1 || v.code != 1 ||
				strings.Count(v.stderr, "finding in") != 1 || !strings.Contains(v.stderr, `"`+c.at+`"`) {
				t.Errorf("sanitize %d with %+v, verify %d (%s); want the one finding at %s of both", r.code, report.Findings,
					v.code, v.stderr, c.at)
			}
		})
	}
	t.Run("a schema served elsewhere is a resource, whose names verify finds", func(t *testing.T) {
		t.Parallel()
		if v := runVerify(t, "--in", small(t, nil, jsonAt(sys, defined(`{"description": "rvhost77"}`)))); v.code != 1 ||
			!strings.Contains(v.stderr, host+"/<match>") {
			t.Errorf("exit %d (%s); want the name under HostName", v.code, v.stderr)
		}
	})
}
