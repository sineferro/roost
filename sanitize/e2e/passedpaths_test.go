// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A machine's label that is left when the domain after it is replaced is told of, in a body, a header and a trace.
func TestLabelsLeftAreTold(t *testing.T) {
	t.Parallel()
	bodies := []served{jsonAt(sys, `{"HostName": "ex1.examplecorp.example"}`),
		jsonAt("/redfish/v1/Managers/1", `{"FirmwareVersion": "1.02.03 (build gpu-build7.examplecorp.example)"}`)}
	told := func(what string, code int, kept []keptEntry, fields ...string) {
		for _, field := range fields {
			if code != 0 || !slices.ContainsFunc(kept, func(k keptEntry) bool {
				return k.Field == field && strings.Contains(k.Text, "gpu-build7.dom-")
			}) {
				t.Errorf("%s: exit %d, %+v; want the label told under %s", what, code, kept, field)
			}
		}
	}
	out, r := sanitized(t, small(t, nil, bodies...), testKey)
	told("a capture", r.code, reportOf(t, out).Kept, "FirmwareVersion")
	r, traced, _ := handled(t, []handLine{get(sys, 200, jsonType, bodies[0].body),
		get("/redfish/v1/Managers/1", 200, jsonType, bodies[1].body, "X-Rv", "gpu-build7.examplecorp.example")})
	told("a trace", r.code, reportAt(t, traced).Kept, "FirmwareVersion", "X-Rv")
	const fqdn = "gpu-build7.examplecorp.example"
	fixed := jsonAt("/redfish/v1/Managers/1", `{"ReadingUnits": "`+fqdn+`"}`)
	r, traced, _ = handled(t, []handLine{get(sys, 200, jsonType, bodies[0].body),
		get("/redfish/v1/Managers/1", 200, jsonType, fixed.body, "Content-Security-Policy", "default-src 'self' "+fqdn,
			"Access-Control-Allow-Origin", fqdn, "Vary", fqdn)})
	told("where the protocol fixes the words", r.code, reportAt(t, traced).Kept, "ReadingUnits", "Content-Security-Policy",
		"Access-Control-Allow-Origin", "Vary")
}

// A label is told of too where a link goes on outside the tree or by a name that paths passes over, in a metrics file's help and
// in what ipmitool writes itself.
func TestLabelsLeftElsewhereAreTold(t *testing.T) {
	t.Parallel()
	const domain = ".examplecorp.example"
	const host = "https://ex1" + domain
	known := get(sys, 200, jsonType, `{"HostName": "ex1`+domain+`"}`)
	for header, v := range map[string]string{"Location": host + "/Redfish/v1/Systems/rvlab16",
		"Content-Location": "/ui/rvlab18/index", "Link": "<" + host + "/redfish/v1/Registries/rvlab23" + domain + ">"} {
		r, traced, _ := handled(t, []handLine{known, get("/redfish/v1/Managers/1", 200, jsonType, `{}`, header, v)})
		if kept := reportAt(t, traced).Kept; r.code != 0 || !slices.ContainsFunc(kept, func(k keptEntry) bool {
			return k.Field == header && strings.Contains(k.Text, "rvlab")
		}) {
			t.Errorf("%s: %s: exit %d, %+v; want it told", header, v, r.code, kept)
		}
	}
	dir := t.TempDir()
	prom := writeTemp(t, partMetrics, "# HELP rv_up served by rvlab27"+domain+"\n# TYPE rv_up gauge\nrv_up 1\n")
	out, r := sanitized(t, small(t, nil, jsonAt(sys, `{"HostName": "ex1`+domain+`"}`)), testKey, "--metrics", prom,
		"--metrics-out", filepath.Join(dir, partMetrics))
	if kept := reportOf(t, out).Kept; r.code != 0 || !slices.ContainsFunc(kept, func(k keptEntry) bool {
		return k.Field == "help" && strings.Contains(k.Text, "rvlab27")
	}) {
		t.Errorf("help: exit %d, %+v; want it told", r.code, kept)
	}
	out, r = sanitized(t, ipmiDir(t, map[string]string{"sdr": "Temp | rvlab06" + domain + " | ok\n",
		"mc-info": "Manufacturer Name         : rvlab10" + domain +
			"\nAdditional Device Support :\n    rvlab11" + domain + "\n",
		"lan-print": "MAC Address             : rvlab15" + domain + "\n"}), testKey,
		"--trace", handTrace(t, handHost, []handLine{known}, "", nil), "--trace-out", filepath.Join(dir, partTrace))
	var told []string
	for _, k := range reportOf(t, out).Kept {
		label, _, _ := strings.Cut(k.Text, ".")
		told = append(told, k.Field+" "+label)
	}
	slices.Sort(told)
	if want := []string{"Additional Device Support rvlab11", "MAC Address rvlab15", "Manufacturer Name rvlab10",
		"cell rvlab06", "label hand"}; r.code != 0 || !slices.Equal(told, want) {
		t.Errorf("IPMI: exit %d, told %q, want %q", r.code, told, want)
	}
}

// A link to a resource of a host whose whole name is replaced tells of nothing.
func TestLinksOfAReplacedHostAreNotTold(t *testing.T) {
	t.Parallel()
	body := `{"HostName": "ex1.examplecorp.example"}`
	const link = "https://ex1.examplecorp.example/redfish/v1/Systems/1"
	r, traced, _ := handled(t, []handLine{get(sys, 200, jsonType, body, "Location", link, "Access-Control-Allow-Origin",
		"https://ex1.examplecorp.example:8443")})
	kept := reportAt(t, traced).Kept
	if r.code != 0 || slices.ContainsFunc(kept, func(k keptEntry) bool { return strings.Contains(k.Text, "host-") }) {
		t.Errorf("exit %d, %+v; want no link told", r.code, kept)
	}
}

// A machine's name that stands in paths alone is told of once, of a capture and of a trace, and one that the run replaces is not.
func TestNamesInPathsAreTold(t *testing.T) {
	t.Parallel()
	const serial = "RVB7K2Q9M4"
	links := `{"SerialNumber": "` + serial + `", "Links": {"Chassis": [{"@odata.id": "/redfish/v1/Chassis/` + serial +
		`"}, {"@odata.id": "/redfish/v1/Chassis/rvsled19"}]}}`
	check := func(what string, code int, kept []keptEntry, from ...string) {
		var told []string
		for _, k := range kept {
			if strings.HasPrefix(k.Text, "rv") {
				told = append(told, k.Text)
			}
			if k.Text != "rvsled19" && strings.HasPrefix(k.Field, "@odata") {
				t.Errorf("%s: a link tells %q", what, k.Text)
			}
		}
		slices.Sort(told)
		if code != 0 || !slices.Equal(told, from) {
			t.Errorf("%s: exit %d, told %q, want %q", what, code, told, from)
		}
	}
	out, r := sanitized(t, small(t, nil, jsonAt(sys, links)), testKey)
	check("a capture", r.code, reportOf(t, out).Kept, "rvsled19")
	r, traced, _ := handled(t, []handLine{get(sys, 200, jsonType, links),
		get("/redfish/v1/Systems/rvhost20", 200, jsonType, "{}")})
	check("a trace", r.code, reportAt(t, traced).Kept, "rvhost20", "rvsled19")
}
