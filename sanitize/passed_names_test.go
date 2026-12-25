// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"slices"
	"testing"
)

// A name or a number of a body that may be of a machine is told of, and those of a schema, a maker or a component are not.
func TestNamesAndNumbersTell(t *testing.T) {
	for body, want := range map[string][]string{
		`{"Oem": {"Rv": {"Units": {"RVB7K2Q9M4": 1, "rvhost19": 1, "AST00448213": 1, "rvperson": 1, "Rvtown hall 4": 1}}}}`: {
			"RVB7K2Q9M4", "rvhost19", "AST00448213", "rvperson", "Rvtown hall 4"},
		`{"Oem": {"Rv": {"Doc": "{\"Units\": {\"RVB7K2Q9M4\": 1}}"}}}`: {"RVB7K2Q9M4"},

		`{"Oem": {"rvcorp": {"GPU_SXM_1": 1, "fan1": 1, "power_state": 1, "RvThing7": 1, "1": 1, "NVMe0": 1}}}`: nil,

		`{"Status@Redfish.Deprecated": 1, "Actions": {"#Rvthing.Reset": {}}, "Attributes": {"rvsetup19x7y": "On"}}`: nil,

		`{"AssetTagNumberNum": 5512098834, "InventoryId": 7733018822, "RackLocationNum": 6612045523, "UnitSNs": 1}`: {
			"5512098834", "7733018822", "6612045523"},

		`{"DeviceId": 8086, "ValidId": -551209.5, "UptimeSeconds": 5512098834, "Total": 1764547200}`: nil,
	} {
		if got := keptBy(t, body); !slices.Equal(got, want) {
			t.Errorf("%s: told %q, want %q", body, got, want)
		}
	}
}

// What an annotation gives of a property's values, and a tag that is no plain one, may hold what a value does.
func TestAnnotationsAndTagsTell(t *testing.T) {
	for body, want := range map[string][]string{
		`{"HostName@Redfish.AllowableValues": ["rvhost19", "Enabled"], "Rack@Redfish.Example": "ask Rvperson"}`: {
			"rvhost19", "ask Rvperson"},

		`{"@odata.etag": "W/\"gpu-n7k4q2-12\"", "Oem": {"Rv": {"ETag": "RVB7K2Q9M4"}}}`: {`W/"gpu-n7k4q2-12"`, "RVB7K2Q9M4"},

		`{"@odata.etag": "\"gpu-7.dom-0a1b2c3d.invalid\"", "a": {"ETag": "\"host-0a1b2c3d\""}}`: {
			`"gpu-7.dom-0a1b2c3d.invalid"`},

		`{"@odata.etag": "W/\"5F3A9C1E\"", "a": {"ETag": "\"1764547200\""}, "b": {"ETag": "Zk93bTlQeDdRMg=="},
			"c": {"ETag": "2026-12-08T13:00:52Z"}, "d": {"ETag": "\"9f86d081884c7d659a2feaa0c55ad015-gzip\""}}`: nil,

		`{"@odata.type": "#Rvthing.v1_0_0.Rvthing", "@odata.context": "/redfish/v1/$metadata#Rvthing.Rvthing",
			"State@Redfish.AllowableValues": ["On", "GracefulRestart"], "@Redfish.Copyright": "Copyright Rvcorp",
			"Power@Redfish.Deprecated": "Please ask Rvcorp"}`: nil,
	} {
		if got := keptBy(t, body); !slices.Equal(got, want) {
			t.Errorf("%s: told %q, want %q", body, got, want)
		}
	}
	p := newPassing()
	p.header("requests.jsonl", "ETag", `"5f3a9c1e"`)
	p.header("requests.jsonl", "ETag", `"RVB7K2Q9M4-0017"`)
	if len(p.list) != 1 || p.list[0].Text != `"RVB7K2Q9M4-0017"` {
		t.Errorf("of the headers %+v is told", p.list)
	}
}
