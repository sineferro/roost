// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"slices"
	"strconv"
	"testing"
)

// A name in a path is told of once, by the first field that holds it, unless it is a component's, a maker's, a pseudonym or
// told of where a member holds it alone.
func TestPathNamesTell(t *testing.T) {
	for _, c := range []struct {
		what, file, body string
		want             []string
	}{
		{"a body's links", "bodies/1.json", `{"@odata.id": "/redfish/v1/Chassis/RVB7K2Q9M4/Power#/PowerControl/0",
			"Up": {"@odata.id": "/redfish/v1/Chassis/RVB7K2Q9M4"}, "Rel": {"@odata.id": "/redfish/v1/Systems/rvhost19"},
			"Coded": {"@odata.id": "/redfish/v1/Systems/rv%20hall%209?$skip=rvquery"},
			"Tag": {"@odata.id": "/redfish/v1/Systems/5512098834"}}`,
			[]string{"RVB7K2Q9M4", "rvhost19", "rv hall 9", "5512098834"}},
		{"usual names", "bodies/1.json", `{"a": ["/redfish/v1/Systems/1", "/redfish/v1/Managers/Self/",
			"/redfish/v1/$metadata#X.X", "/redfish/v1/TytoProbeAbsent",
			"/redfish/v1/Systems/System.Embedded.1/Bios", "/redfish/v1/Chassis/RVX_GPU_SXM_1/Sensors/RVX_GPU_SXM_1_Temp_0",
			"/redfish/v1/Systems/1/LogServices/SEL/Entries/1764547200", "/redfish/v1/JsonSchemas/Rvthing.v1_0_0.json",
			"/redfish/v1/Managers/1/Oem/Rvcorp/RvThings", "/redfish/v1/Systems/1/Actions/Oem/RvThing.Rvreset"]}`, nil},
		{"a machine's name under a maker's", "bodies/1.json",
			`{"a": "/redfish/v1/Oem/Rvcorp/RVB7K2Q9M4"}`, []string{"RVB7K2Q9M4"}},
		{"pseudonyms", "bodies/1.json",
			`{"a": ["/redfish/v1/Chassis/RVDRAWN-7Q2X9K", "/redfish/v1/Chassis/GPU_rvdrawn-7q2x9k.1",
				"/redfish/v1/Systems/host-0a1b2c3d.dom-0a1b2c3d.invalid"]}`,
			nil},
		{"a label left beside a domain's pseudonym", "bodies/1.json", `{"a": "/redfish/v1/Systems/gpu-7.dom-abc123de.invalid"}`,
			[]string{"gpu-7.dom-abc123de.invalid"}},
		{"one told of by its Id", "bodies/1.json", `{"@odata.id": "/redfish/v1/Chassis/RVB7K2Q9M4", "Id": "RVB7K2Q9M4"}`,
			[]string{"RVB7K2Q9M4"}},
		{"a request's", "requests.jsonl", `{"url": "/redfish/v1/Chassis/RVB7K2Q9M4", "respHeaders": [["Link",
			"<https://h/redfish/v1/Chassis/1>; rel=up, </redfish/v1/Chassis/rvhost19>; rel=up"],
			["Content-Location", "/redfish/v1/Systems/rvhost20"]]}`,
			[]string{"RVB7K2Q9M4", "rvhost19", "rvhost20"}},
		{"a trace's, of any tree", "trace/trace.jsonl", `{"path": "/api/hosts/rvhost19", "rawPath": "/api/hosts/rvhost19?x=1",
			"pointer": "/Oem/rvhost20"}`, []string{"rvhost19"}},
	} {
		p := newPassing()
		s, err := newScanner(scanOptions{passed: p})
		if err != nil {
			t.Fatal(err)
		}
		j := &jsonScan{s: s, file: c.file}
		if c.file == "bodies/1.json" {
			j.body, j.set, j.cred = true, baseRules(t), baseRules(t)
		} else {
			j.prefix = []string{"1"}
		}
		if err := j.run([]byte(c.body)); err != nil {
			t.Fatal(err)
		}
		p.settle([]string{"RVDRAWN-7Q2X9K", "dom-abc123de.invalid"})
		var got []string
		for _, k := range met(p) {
			got = append(got, k.Text)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: told %q, want %q", c.what, got, c.want)
		}
	}
}

func TestPathNamesAreBounded(t *testing.T) {
	p := newPassing()
	for i := range maxPassedPaths + 7 {
		p.pathName("bodies/1.json", "a", "rvhost"+strconv.Itoa(i))
	}
	if len(p.paths) != maxPassedPaths {
		t.Errorf("%d names held", len(p.paths))
	}
	p.settle(nil)
	total := 0
	for _, k := range shown(p) {
		total += k.Count
	}
	if total != maxPassedPaths+7 {
		t.Errorf("the list counts %d names", total)
	}
}

// FuzzKept fuzzes what is told of a body: any that is read tells of no component's name in a path and of nothing twice, and
// the values that it gives of attributes each stand in the resource made of them.
func FuzzKept(f *testing.F) {
	for _, s := range []string{`{"a": "/redfish/v1/Chassis/RVB7K2Q9M4/%zz//Oem/x"}`,
		`{"Oem": {"a": {"rvhost19": 551209, "Id": 5512098834}}}`,
		`{"FirmwareVersion": "2.14.0 (rv@rvhost)", "ETag": "W/\"RVB7\"", "a@Redfish.b": "\ud800"}`,
		`{"Id": "Rv", "RegistryEntries": {"Attributes": [{"CurrentValue": "rv\n9", "AttributeName": "A\"b"},` +
			` {"DefaultValue": 7}]}}`} {
		f.Add([]byte(s))
	}
	base := baseRules(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		for at, v := range givenValues(data) {
			doc, in := v.doc()
			if !validJSON(doc) || string(doc[in:in+len(v.value)]) != string(data[at:at+len(v.value)]) {
				t.Fatalf("%q is given as %q", v.value, doc)
			}
		}
		p := newPassing()
		s, err := newScanner(scanOptions{passed: p})
		if err != nil {
			t.Fatal(err)
		}
		if (&jsonScan{s: s, file: "bodies/1.json", body: true, set: base, cred: base}).run(data) != nil {
			return
		}
		for _, n := range p.paths {
			if componentName(n.text) || n.count < 1 {
				t.Fatalf("held the name %+v", n)
			}
		}
		p.settle(nil)
		seen := map[passedText]bool{}
		for _, k := range shown(p) {
			k.Count = 0
			if seen[k] {
				t.Fatalf("told %+v twice", k)
			}
			seen[k] = true
		}
	})
}
