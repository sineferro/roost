// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/trace"
)

// plantedNames are members that hold what tells of a machine, a place, a person or a site, each with a value of its own: the
// schemas' properties, and names as a vendor makes them.
const plantedNames = `{"@odata.type": "#ComputerSystem.v1_20_0.ComputerSystem", "@odata.id": "/redfish/v1/Systems/1", "Id": "1",
 "Model": "RV-900", "PartNumber": "RV900-A1", "BiosVersion": "RV2.10.3",
 "Ethernet": {"LLDPReceive": {"SystemName": "rvleaf1", "SystemDescription": "Rvos 9.1 on rvleaf", "ChassisId": "rvchassis77"}},
 "RemoteServerHostName": "rvremote1", "NTPServer": "rvntp.rv.example", "DNSServer": "10.77.8.1",
 "TimeZoneName": "Rvland/Rvcity", "Location": {"PartLocation": {"ServiceLabel": "RVBAY-77"}, "Latitude": 47.123456,
 "Longitude": 8.654321}, "ServiceIdentification": "rvservice7", "UserLabel": "rvlabel user",
 "Oem": {"Rv": {"BoardSerial": "RVB0001X", "ChassisSN": "RVB0002X", "SN": "RVB0003X", "SerialNo": "RVB0004X",
  "serial_number": "RVB0005X", "SystemAssetTag": "RVB0006X", "ServerAssetTag": "RVB0007X", "ServerFQDN": "rvfqdn.rv.example",
  "BMCHostName": "rvbmchost", "NodeName": "rvnodename", "LastLoginUser": "rvlastuser", "LoginName": "rvlogin", "User": "rvuser",
  "Owner": "Rvowner Person", "SysLocation": "Rvtown hall 4", "SysContact": "Rvcontact Person",
  "IscsiInitiatorName": "iqn.2026-01.rv:init", "LDAPBindDN": "cn=rvbind,dc=rv", "AdminPin": "471147", "Pin": "815815",
  "PPIN": "0x2b3c4d5e6f708192", "SerialConsole": "Rvconsole", "HostPowerState": "On", "UserEnabled": true}},
 "ProcessorId": {"ProtectedIdentificationNumber": "2b3c4d5e6f708193"},
 "FibreChannel": {"AssociatedWorldWideNames": ["5000c500a1b2c3d4"]},
 "InfiniBand": {"AssociatedPortGUIDs": ["506b:4b03:00a1:b2c5"], "AssociatedNodeGUIDs": ["506b4b0300a1b2c6"],
  "AssociatedSystemGUIDs": ["0x506b4b0300a1b2c7"], "SystemGUIDs": ["506b4b0300a1b2c8"]},
 "Short": {"UserName": "bob", "HostName": "db1", "Rack": "B12"},
 "Description": "urn:uuid:3f2a9c1e-7b4d-4e6f-9a10-2b3c4d5e6f70 GPU-3f2a9c1e-7b4d-4e6f-9a10-2b3c4d5e6f71 NIC1-0e:11:22:a3:44:55 ` +
	`0e:11:22:a3:44:56-eth0 enx0e1122a34457 naa.5000c500a1b2c3d5 node10.77.3.11",
 "Note": "ask Rvperson of hall 9"}`

// Of a value planted in each place that a capture has for one, none is left in the output but what the report shows to its
// reader, and what a client reads by stays true.
func TestNothingPlantedLeavesUntold(t *testing.T) {
	t.Parallel()
	edit := func(c *capdir.Capture) { c.Note, c.PlatformID = "rvnote for hall 3", "rvplatform9" }
	doc := jsonAt(sys, plantedNames)
	doc.headers = append(doc.headers, [][2]string{{"Via", "1.1 rvproxy.rv.example (rvsquid)"}, {"X-Served-By", "rvserved1"},
		{"X-Forwarded-For", "10.77.3.13"},
		{"X-Request-Id", "rvrequest-0001"}, {"Server", "rvhttpd/2.1"}, {"X-Rv-Thing", "rvthing 7"},
		{"X-Chassis-Serial", "RVB0008X"}}...)
	prom := writeTemp(t, partMetrics, "# HELP rv_up of rv\n# TYPE rv_up gauge\nrv_up{gpu=\"0\","+
		`UUID="GPU-3f2a9c1e-7b4d-4e6f-9a10-2b3c4d5e6f72",Hostname="rvmetrics1",pod="rvpod-7f",namespace="rvteam",`+
		`instance="10.77.3.12:9400",node="k8s",mac="0e:11:22:a3:44:58",note="rvmetric note"} 1`+"\n")
	metrics := filepath.Join(t.TempDir(), partMetrics)
	out, r := sanitized(t, small(t, edit, doc, jsonAt(sys+"/2", `{"Name": "to bob"}`)), testKey, "--metrics", prom,
		"--metrics-out", metrics)
	report := reportOf(t, out)
	if r.code != 0 || len(report.Findings) > 0 {
		t.Fatalf("exit %d (%q), findings %+v; want a clean run", r.code, r.stderr, report.Findings)
	}

	told := map[string]string{ // what no rule knows, by the field that the report shows it under
		"rvnote": "note", "rvplatform9": "platformId", "rvsquid": "Via", "rvhttpd": "Server", "rvthing": "X-Rv-Thing",
		"rvperson": "Note", "rvconsole": "SerialConsole", "rvmetric note": "note",
	}
	body := string(bodyFor(t, out, sys))
	all := strings.ToLower(body + string(readFile(t, filepath.Join(out, "requests.jsonl"))) +
		string(readFile(t, filepath.Join(out, "capture.json"))) + string(readFile(t, metrics)))
	for text, field := range told {
		if !slices.ContainsFunc(report.Kept, func(k keptEntry) bool {
			return k.Field == field && strings.Contains(strings.ToLower(k.Text), text)
		}) {
			t.Errorf("%q is not in the report's kept under %s", text, field)
		}
		all = strings.ReplaceAll(all, text, "")
	}
	for _, kept := range []string{`"model": "rv-900"`, `"partnumber": "rv900-a1"`, `"biosversion": "rv2.10.3"`,
		`"@odata.id": "/redfish/v1/systems/1"`, `"id": "1"`, `"hostpowerstate": "on"`, `"userenabled": true`} {
		if !strings.Contains(all, kept) {
			t.Errorf("%s is no longer in the body", kept)
		}
		all = strings.ReplaceAll(all, kept, "")
	}
	for _, name := range []string{`"rv":`, "rv_up", " of rv", "x-rv-thing"} { // a namespace, a metric and a header stay
		all = strings.ReplaceAll(all, name, "")
	}
	if i := regexp.MustCompile(`\brv`).FindStringIndex(all); i != nil {
		t.Errorf("a planted value is left: ...%s...", all[max(0, i[0]-40):min(len(all), i[0]+60)])
	}
	for _, v := range []string{"hall 4", "person", "3f2a9c1e", "47.1", "8.65", "10.77.", "471147", "815815", "5e6f7", "a1b2c",
		"a1:b2c5", "a3:44:5", "1122a3", `"bob"`, `"db1"`, `"b12"`, "k8s"} {
		if i := strings.Index(all, v); i >= 0 {
			t.Errorf("%q is left: ...%s...", v, all[max(0, i-40):min(len(all), i+60)])
		}
	}
	if note := string(bodyFor(t, out, sys+"/2")); !strings.Contains(note, "to bob") {
		t.Errorf("a short account was swept from another text: %s", note)
	}
	if !strings.Contains(r.stdout, "no rule knows what") {
		t.Errorf("the run closed with %q, which does not point to the report's kept", r.stdout)
	}
	if v := runCommand(t, "verify", "--in", out); v.code != 0 {
		t.Errorf("verify exited %d: %s", v.code, v.stderr)
	}
}

// Verify finds a name or an account that stands unreplaced under a member that names one, and nothing where the word is a
// setting or a pseudonym.
func TestVerifyFindsNames(t *testing.T) {
	t.Parallel()
	for body, found := range map[string]string{
		`{"HostName": "rvhost1"}`: "/HostName", `{"UserName": "bob"}`: "/UserName",
		`{"Oem": {"NodeName": "rvnode"}}`: "/Oem/<match>",
		`{"SystemName": "rvleaf1"}`:       "/SystemName", `{"HostName": "host-0a1b2c3d", "UserName": "user-0a1b2c3d"}`: "",
		`{"HostName": "Unknown", "Oem": {"NodeOwner": "Enabled"}, "Contact": "mail user-0a1b2c3d at rv"}`: "",
	} {
		r := runCommand(t, "verify", "--in", small(t, nil, jsonAt(sys, body)))
		if want := map[bool]int{true: 0, false: 1}[found == ""]; r.code != want || !strings.Contains(r.stdout+r.stderr, found) {
			t.Errorf("%s: exit %d (%s%s), want %d at %q", body, r.code, r.stdout, r.stderr, want, found)
		}
	}
}

// A trace's headers lose the hosts and the request's number that a capture's do.
func TestTraceHeadersNameHosts(t *testing.T) {
	t.Parallel()
	r, out, tr := handled(t, []handLine{get("/redfish/v1", 200, jsonType, `{"Name": "plain"}`, "Via", "1.1 rvproxy1, 1.1 db1",
		"X-Request-Id", "rvrequest-0001", "X-Rv", "rvthing 7")})
	nowhere(t, out, []string{"rvproxy1", "rvrequest-0001", "db1"})
	if n := len(tr.Lines[0].ReqHeaderList); r.code != 0 || n != 3 {
		t.Fatalf("exit %d (%s), %d headers", r.code, r.stderr, n)
	}
	if kept := reportAt(t, out).Kept; !slices.ContainsFunc(kept, func(k keptEntry) bool { return k.Text == "rvthing 7" }) {
		t.Errorf("the report's kept %+v lacks the header no rule knows", kept)
	}
}

// The run's label and the client's role are texts of the operator's and the BMC's: what came through of them is told, and a
// role of the schemas or none is not.
func TestTraceLabelAndRoleAreTold(t *testing.T) {
	t.Parallel()
	for role, told := range map[string]bool{"Rvteam-ops": true, "Administrator": false, trace.RoleUnknown: false} {
		dir := handTrace(t, handHost, []handLine{get("/redfish/v1", 200, jsonType, `{"Name": "plain"}`)}, role, nil)
		r, out := sanitizeHand(t, dir, testKey)
		if r.code != 0 {
			t.Fatalf("exit %d (%s)", r.code, r.stderr)
		}
		kept := map[string]string{}
		for _, k := range reportAt(t, out).Kept {
			if k.File == "trace/trace.jsonl" {
				kept[k.Field] = k.Text
			}
		}
		want := map[string]string{"label": "hand"}
		if told {
			want["role"] = role
		}
		if !maps.Equal(kept, want) {
			t.Errorf("the role %s: the report keeps %q, want %q", role, kept, want)
		}
	}
}
